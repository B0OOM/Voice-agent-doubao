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

func NewManager(sessions *session.Manager) *Manager {
	return &Manager{sessions: sessions}
}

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

func (m *Manager) Stop(taskID string) error {
	process := m.activeProcess(taskID)
	if process == nil {
		return nil
	}

	return process.stop(helperStopTimeout)
}

func (m *Manager) StopAll() error {
	process := m.activeProcess("")
	if process == nil {
		return nil
	}
	return process.stop(helperStopTimeout)
}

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

func (m *Manager) waitForExit(process *helperProcess) {
	err := process.cmd.Wait()
	process.done <- err

	m.handleProcessExit(process, err)
	m.clearActive(process)
}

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

func (m *Manager) handleConnectionState(taskID string, state int) {
	switch state {
	case 3, 5:
		m.setRTCConnected(taskID, true)
	case 1, 4, 6, 7:
		m.setRTCConnected(taskID, false)
	}
	m.appendLog(taskID, "info", "native rtc connection state changed", fmt.Sprintf("%d", state))
}

func (m *Manager) handleJoinedEvent(process *helperProcess, event helperEvent) {
	m.handleRTCStateEvent(process.taskID, true, "success", "native rtc joined room", strings.TrimSpace(event.RoomID))
	process.signalReady(nil)
}

func (m *Manager) handleRTCStateEvent(taskID string, connected bool, level string, message string, detail string) {
	m.setRTCConnected(taskID, connected)
	m.appendLog(taskID, level, message, detail)
}

func (m *Manager) handleHelperError(process *helperProcess, event helperEvent) {
	detail := strings.TrimSpace(event.Detail)
	m.appendLog(process.taskID, "error", event.Message, detail)
	if readyErr := helperEventError(event); readyErr != nil {
		process.signalReady(readyErr)
	}
}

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

func (m *Manager) publishEvent(event model.NormalizedEvent) {
	if m.sessions == nil {
		return
	}
	m.sessions.PublishEvent(event)
}

func (m *Manager) setRTCConnected(taskID string, connected bool) {
	if m.sessions == nil {
		return
	}
	m.sessions.SetRTCConnected(taskID, connected)
}

func (m *Manager) appendLog(taskID string, level string, message string, detail string) {
	if m.sessions == nil {
		return
	}
	m.sessions.AppendLog(taskID, level, message, detail)
}

func (m *Manager) setMicState(taskID string, level int, vad int) {
	if m.sessions == nil {
		return
	}
	m.sessions.SetMicState(taskID, level, vad)
}

func (m *Manager) clearActive(process *helperProcess) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == process {
		m.active = nil
	}
}

func (m *Manager) hasActiveProcess() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.active != nil
}

func (m *Manager) trySetActive(process *helperProcess) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active != nil {
		return false
	}
	m.active = process
	return true
}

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

func (p *helperProcess) waitReady(timeout time.Duration) error {
	select {
	case err := <-p.ready:
		return err
	case <-time.After(timeout):
		return fmt.Errorf("native rtc helper did not become ready within %s", timeout)
	}
}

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

func (p *helperProcess) signalReady(err error) {
	p.readyOnce.Do(func() {
		p.ready <- err
	})
}

func (p *helperProcess) closeInput() error {
	if p.stdin == nil {
		return nil
	}
	_, _ = io.WriteString(p.stdin, "stop\n")
	err := p.stdin.Close()
	p.stdin = nil
	return err
}

func (p *helperProcess) canKill() bool {
	return p.cmd != nil && p.cmd.Process != nil
}

func (p *helperProcess) kill() error {
	if !p.canKill() {
		return nil
	}
	return p.cmd.Process.Kill()
}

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
