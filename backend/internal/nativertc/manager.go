package nativertc

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"voice-agent-backend/internal/config"
	"voice-agent-backend/internal/model"
	"voice-agent-backend/internal/rtc"
	"voice-agent-backend/internal/session"
)

var ErrSessionBusy = errors.New("native rtc session already running")

const (
	helperReadyTimeout = 8 * time.Second
	helperStopTimeout  = 5 * time.Second
	helperKillTimeout  = 2 * time.Second
)

type Manager struct {
	mu       sync.Mutex
	sessions *session.Manager
	active   *helperProcess
}

type helperProcess struct {
	taskID    string
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	done      chan error
	ready     chan error
	readyOnce sync.Once
}

type helperEvent struct {
	Type            string `json:"type"`
	Level           string `json:"level"`
	Message         string `json:"message"`
	Detail          string `json:"detail"`
	Scope           string `json:"scope"`
	SenderUserID    string `json:"senderUserId"`
	PayloadBase64   string `json:"payloadBase64"`
	State           int    `json:"state"`
	RoomID          string `json:"roomId"`
	UserID          string `json:"userId"`
	LinearVolume    int    `json:"linearVolume"`
	NonlinearVolume int    `json:"nonlinearVolume"`
	VAD             int    `json:"vad"`
}

// NewManager 创建 native rtc helper 管理器。
func NewManager(sessions *session.Manager) *Manager {
	return &Manager{sessions: sessions}
}

// Start 启动一个新的 helper 会话，并等待它真正进房 ready。
func (m *Manager) Start(cfg *config.AppConfig, taskID string) error {
	target, err := resolveHelperTarget(cfg.RTCRuntime)
	if err != nil {
		return err
	}

	if m.hasActiveProcess() {
		return ErrSessionBusy
	}

	executable, err := ensureHelperBinary(target)
	if err != nil {
		return err
	}

	sdkBin, err := sdkBinPath(target)
	if err != nil {
		return err
	}

	token, _, err := rtc.GenerateToken(
		cfg.RTCAppID,
		cfg.RTCAppKey,
		cfg.RoomID,
		cfg.UserID,
		cfg.TokenTTLSeconds,
	)
	if err != nil {
		return fmt.Errorf("generate rtc token failed: %w", err)
	}

	command, displayCommand, err := newHelperCommand(target, executable, sdkBin, cfg, token)
	if err != nil {
		return err
	}

	process, stdout, stderr, err := startHelperProcess(command, taskID)
	if err != nil {
		return err
	}

	if !m.trySetActive(process) {
		_ = process.closeInput()
		_ = process.kill()
		return ErrSessionBusy
	}

	m.appendLog(taskID, "info", "native rtc helper started", displayCommand)

	go m.consumeStdout(process, stdout)
	go m.consumeStderr(process, stderr)
	go m.waitForExit(process)

	if err := process.waitReady(helperReadyTimeout); err != nil {
		_ = process.stop(helperKillTimeout + time.Second)
		m.clearActive(process)
		return err
	}

	return nil
}

// Stop 停止指定任务对应的 helper 进程。
func (m *Manager) Stop(taskID string) error {
	process := m.activeProcess(taskID)
	if process == nil {
		return nil
	}

	return process.stop(helperStopTimeout)
}

// StopAll 停止当前全部 helper 进程。
func (m *Manager) StopAll() error {
	process := m.activeProcess("")
	if process == nil {
		return nil
	}
	return process.stop(helperStopTimeout)
}

// consumeStdout 持续读取 helper 标准输出，并把每一行 JSON 事件分发出去。
func (m *Manager) consumeStdout(process *helperProcess, reader io.Reader) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var event helperEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			m.appendLog(process.taskID, "warn", "native rtc helper emitted invalid json", line)
			continue
		}

		m.dispatchHelperEvent(process, event)
	}

	if err := scanner.Err(); err != nil {
		m.appendLog(process.taskID, "error", "read native rtc helper stdout failed", err.Error())
		process.signalReady(fmt.Errorf("read native rtc helper stdout failed: %w", err))
	}
}

// consumeStderr 持续读取 helper 标准错误，并转换成后端日志。
func (m *Manager) consumeStderr(process *helperProcess, reader io.Reader) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		m.appendLog(process.taskID, "warn", "native rtc helper stderr", line)
	}

	if err := scanner.Err(); err != nil {
		m.appendLog(process.taskID, "error", "read native rtc helper stderr failed", err.Error())
	}
}

// waitForExit 等待 helper 退出，并统一做清理和状态回写。
func (m *Manager) waitForExit(process *helperProcess) {
	err := process.cmd.Wait()
	process.done <- err

	m.handleProcessExit(process, err)
	m.clearActive(process)
}

// dispatchHelperEvent 按 helper 事件类型分发到对应处理函数。
func (m *Manager) dispatchHelperEvent(process *helperProcess, event helperEvent) {
	switch event.Type {
	case "joined":
		m.handleJoinedEvent(process, event)
	case "left":
		m.handleRTCStateEvent(process.taskID, false, "info", "native rtc left room", "")
	case "stopped":
		m.handleRTCStateEvent(process.taskID, false, "info", "native rtc stopped", "")
	case "connection_state":
		m.handleConnectionState(process.taskID, event.State)
	case "log":
		m.appendLog(process.taskID, normalizeLogLevel(event.Level), event.Message, event.Detail)
	case "mic_level":
		m.setMicState(process.taskID, event.LinearVolume, event.VAD)
	case "error":
		m.handleHelperError(process, event)
	case "binary_message":
		m.handleBinaryMessage(process, event)
	}
}

// handleConnectionState 把 RTC 连接状态码映射成布尔连接状态并写日志。
func (m *Manager) handleConnectionState(taskID string, state int) {
	switch state {
	case 3, 5:
		m.setRTCConnected(taskID, true)
	case 1, 4, 6, 7:
		m.setRTCConnected(taskID, false)
	}
	m.appendLog(taskID, "info", "native rtc connection state changed", fmt.Sprintf("%d", state))
}

// handleJoinedEvent 在 helper 成功进房后更新状态并发出 ready 信号。
func (m *Manager) handleJoinedEvent(process *helperProcess, event helperEvent) {
	m.handleRTCStateEvent(process.taskID, true, "success", "native rtc joined room", strings.TrimSpace(event.RoomID))
	process.signalReady(nil)
}

// handleRTCStateEvent 统一处理 RTC 连接状态更新和日志写入。
func (m *Manager) handleRTCStateEvent(taskID string, connected bool, level string, message string, detail string) {
	m.setRTCConnected(taskID, connected)
	m.appendLog(taskID, level, message, detail)
}

// handleHelperError 处理 helper 主动上报的 error 事件。
func (m *Manager) handleHelperError(process *helperProcess, event helperEvent) {
	detail := strings.TrimSpace(event.Detail)
	m.appendLog(process.taskID, "error", event.Message, detail)
	if readyErr := helperEventError(event); readyErr != nil {
		process.signalReady(readyErr)
	}
}

// handleBinaryMessage 解码 RTC 二进制消息，并转换成后端统一事件。
func (m *Manager) handleBinaryMessage(process *helperProcess, event helperEvent) {
	payload, err := base64.StdEncoding.DecodeString(event.PayloadBase64)
	if err != nil {
		m.appendLog(process.taskID, "error", "decode rtc binary message failed", err.Error())
		return
	}
	timestamp := model.NowMillis()
	for _, normalized := range normalizeBinaryMessage(payload, process.taskID, event.SenderUserID, timestamp) {
		m.publishEvent(normalized)
	}
}

// handleProcessExit 在 helper 退出后统一回写 RTC 状态和日志。
func (m *Manager) handleProcessExit(process *helperProcess, err error) {
	m.setRTCConnected(process.taskID, false)
	if err != nil {
		m.appendLog(process.taskID, "error", "native rtc helper exited", err.Error())
		process.signalReady(fmt.Errorf("native rtc helper exited: %w", err))
		return
	}
	m.appendLog(process.taskID, "info", "native rtc helper exited", "")
	process.signalReady(nil)
}

// publishEvent 把统一事件交给会话层继续归并和广播。
func (m *Manager) publishEvent(event model.NormalizedEvent) {
	if m.sessions == nil {
		return
	}
	m.sessions.PublishEvent(event)
}

// setRTCConnected 把 RTC 连接状态透传给会话层。
func (m *Manager) setRTCConnected(taskID string, connected bool) {
	if m.sessions == nil {
		return
	}
	m.sessions.SetRTCConnected(taskID, connected)
}

// appendLog 把 helper 日志透传给会话层。
func (m *Manager) appendLog(taskID string, level string, message string, detail string) {
	if m.sessions == nil {
		return
	}
	m.sessions.AppendLog(taskID, level, message, detail)
}

// setMicState 把麦克风音量和 VAD 透传给会话层。
func (m *Manager) setMicState(taskID string, level int, vad int) {
	if m.sessions == nil {
		return
	}
	m.sessions.SetMicState(taskID, level, vad)
}

// clearActive 在确认当前活跃进程就是目标进程时清空 active 指针。
func (m *Manager) clearActive(process *helperProcess) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == process {
		m.active = nil
	}
}

// hasActiveProcess 判断当前是否已有正在运行的 helper。
func (m *Manager) hasActiveProcess() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active != nil
}

// trySetActive 尝试把某个 helper 设为当前唯一活跃进程。
func (m *Manager) trySetActive(process *helperProcess) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active != nil {
		return false
	}
	m.active = process
	return true
}

// activeProcess 读取当前活跃 helper；如传 taskID，则要求任务匹配。
func (m *Manager) activeProcess(taskID string) *helperProcess {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == nil {
		return nil
	}
	if taskID != "" && m.active.taskID != taskID {
		return nil
	}
	return m.active
}

// waitReady 等待 helper 回传 ready 结果，避免仅以“进程已启动”误判成功。
func (p *helperProcess) waitReady(timeout time.Duration) error {
	select {
	case err := <-p.ready:
		return err
	case <-time.After(timeout):
		return fmt.Errorf("native rtc helper did not become ready within %s", timeout)
	}
}

// stop 先尝试优雅停止 helper，超时后再退回 kill。
func (p *helperProcess) stop(timeout time.Duration) error {
	_ = p.closeInput()

	select {
	case err := <-p.done:
		return err
	case <-time.After(timeout):
		if !p.canKill() {
			return errors.New("native rtc helper stop timed out")
		}
		_ = p.kill()
		select {
		case err := <-p.done:
			return err
		case <-time.After(helperKillTimeout):
			return errors.New("native rtc helper kill timed out")
		}
	}
}

// signalReady 只向 ready 通道发送一次结果。
func (p *helperProcess) signalReady(err error) {
	p.readyOnce.Do(func() {
		p.ready <- err
	})
}

// closeInput 通过标准输入给 helper 发 stop 指令。
func (p *helperProcess) closeInput() error {
	if p.stdin == nil {
		return nil
	}
	_, _ = io.WriteString(p.stdin, "stop\n")
	err := p.stdin.Close()
	p.stdin = nil
	return err
}

// canKill 判断当前 helper 是否还具备可 kill 的进程句柄。
func (p *helperProcess) canKill() bool {
	return p.cmd != nil && p.cmd.Process != nil
}

// kill 强制终止 helper 进程。
func (p *helperProcess) kill() error {
	if !p.canKill() {
		return nil
	}
	return p.cmd.Process.Kill()
}

// startHelperProcess 负责准备 stdin/stdout/stderr 管道并真正启动 helper。
func startHelperProcess(command *exec.Cmd, taskID string) (*helperProcess, io.Reader, io.Reader, error) {
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("prepare helper stdout failed: %w", err)
	}
	stderr, err := command.StderrPipe()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("prepare helper stderr failed: %w", err)
	}
	stdin, err := command.StdinPipe()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("prepare helper stdin failed: %w", err)
	}
	if err := command.Start(); err != nil {
		return nil, nil, nil, fmt.Errorf("start native rtc helper failed: %w", err)
	}

	return &helperProcess{
		taskID: taskID,
		cmd:    command,
		stdin:  stdin,
		done:   make(chan error, 1),
		ready:  make(chan error, 1),
	}, stdout, stderr, nil
}

// helperEventError 把 helper 事件中的 message/detail 转成标准 Go error。
func helperEventError(event helperEvent) error {
	message := strings.TrimSpace(event.Message)
	detail := strings.TrimSpace(event.Detail)
	if message == "" {
		return nil
	}
	if detail == "" {
		return errors.New(message)
	}
	return fmt.Errorf("%s: %s", message, detail)
}

// ensureHelperBinary 确保 helper 二进制存在且比源码/构建脚本更新。
func ensureHelperBinary(target helperTarget) (string, error) {
	executable, err := helperBinaryPath(target)
	if err != nil {
		return "", err
	}

	source, err := helperSourcePath(target)
	if err != nil {
		return "", err
	}

	buildScript, err := helperBuildScriptPath(target)
	if err != nil {
		return "", err
	}

	needsBuild := false
	executableInfo, executableErr := os.Stat(executable)
	if executableErr != nil {
		if !errors.Is(executableErr, os.ErrNotExist) {
			return "", executableErr
		}
		needsBuild = true
	}

	if !needsBuild {
		for _, dependency := range []string{source, buildScript} {
			info, err := os.Stat(dependency)
			if err != nil {
				return "", err
			}
			if info.ModTime().After(executableInfo.ModTime()) {
				needsBuild = true
				break
			}
		}
	}

	if !needsBuild {
		return executable, nil
	}

	if err := buildHelper(target, buildScript); err != nil {
		return "", err
	}

	return executable, nil
}

// normalizeLogLevel 把 helper 日志等级统一成后端内部等级。
func normalizeLogLevel(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "error":
		return "error"
	case "warn", "warning":
		return "warn"
	case "success":
		return "success"
	default:
		return "info"
	}
}
