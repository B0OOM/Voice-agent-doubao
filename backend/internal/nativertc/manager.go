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
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"voice-agent-backend/internal/config"
	"voice-agent-backend/internal/model"
	"voice-agent-backend/internal/rtc"
	"voice-agent-backend/internal/session"
)

var ErrSessionBusy = errors.New("native rtc session already running")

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
	if runtime.GOOS != "windows" {
		return fmt.Errorf("native rtc helper is only supported on Windows")
	}

	m.mu.Lock()
	if m.active != nil {
		m.mu.Unlock()
		return ErrSessionBusy
	}
	m.mu.Unlock()

	executable, err := ensureHelperBinary()
	if err != nil {
		return err
	}

	sdkBin, err := sdkBinPath()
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

	command := exec.Command(
		executable,
		"--app-id", cfg.RTCAppID,
		"--room-id", cfg.RoomID,
		"--user-id", cfg.UserID,
		"--token", token,
		"--source-language", cfg.SourceLanguage,
	)
	command.Dir = filepath.Dir(executable)
	command.Env = withSDKBin(os.Environ(), sdkBin)

	stdout, err := command.StdoutPipe()
	if err != nil {
		return fmt.Errorf("prepare helper stdout failed: %w", err)
	}
	stderr, err := command.StderrPipe()
	if err != nil {
		return fmt.Errorf("prepare helper stderr failed: %w", err)
	}
	stdin, err := command.StdinPipe()
	if err != nil {
		return fmt.Errorf("prepare helper stdin failed: %w", err)
	}

	if err := command.Start(); err != nil {
		return fmt.Errorf("start native rtc helper failed: %w", err)
	}

	process := &helperProcess{
		taskID: taskID,
		cmd:    command,
		stdin:  stdin,
		done:   make(chan error, 1),
		ready:  make(chan error, 1),
	}

	m.mu.Lock()
	if m.active != nil {
		m.mu.Unlock()
		_ = stdin.Close()
		_ = command.Process.Kill()
		return ErrSessionBusy
	}
	m.active = process
	m.mu.Unlock()

	m.appendLog(taskID, "info", "native rtc helper started", executable)

	go m.consumeStdout(process, stdout)
	go m.consumeStderr(process, stderr)
	go m.waitForExit(process)

	if err := process.waitReady(8 * time.Second); err != nil {
		_ = process.stop(3 * time.Second)
		m.clearActive(process)
		return err
	}

	return nil
}

func (m *Manager) Stop(taskID string) error {
	m.mu.Lock()
	process := m.active
	if process == nil || (taskID != "" && process.taskID != taskID) {
		m.mu.Unlock()
		return nil
	}
	m.mu.Unlock()

	return process.stop(5 * time.Second)
}

func (m *Manager) StopAll() error {
	m.mu.Lock()
	process := m.active
	m.mu.Unlock()

	if process == nil {
		return nil
	}
	return process.stop(5 * time.Second)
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

		m.handleHelperEvent(process, event)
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

	m.setRTCConnected(process.taskID, false)
	if err != nil {
		m.appendLog(process.taskID, "error", "native rtc helper exited", err.Error())
		process.signalReady(fmt.Errorf("native rtc helper exited: %w", err))
	} else {
		m.appendLog(process.taskID, "info", "native rtc helper exited", "")
		process.signalReady(nil)
	}

	m.clearActive(process)
}

func (m *Manager) handleHelperEvent(process *helperProcess, event helperEvent) {
	switch event.Type {
	case "joined":
		m.setRTCConnected(process.taskID, true)
		m.appendLog(process.taskID, "success", "native rtc joined room", strings.TrimSpace(event.RoomID))
		process.signalReady(nil)
	case "left":
		m.setRTCConnected(process.taskID, false)
		m.appendLog(process.taskID, "info", "native rtc left room", "")
	case "stopped":
		m.setRTCConnected(process.taskID, false)
		m.appendLog(process.taskID, "info", "native rtc stopped", "")
	case "connection_state":
		m.handleConnectionState(process.taskID, event.State)
	case "log":
		m.appendLog(process.taskID, normalizeLogLevel(event.Level), event.Message, event.Detail)
	case "mic_level":
		m.setMicState(process.taskID, event.LinearVolume, event.VAD)
	case "error":
		detail := strings.TrimSpace(event.Detail)
		m.appendLog(process.taskID, "error", event.Message, detail)
		if event.Message != "" {
			if detail != "" {
				process.signalReady(fmt.Errorf("%s: %s", event.Message, detail))
			} else {
				process.signalReady(errors.New(event.Message))
			}
		}
	case "binary_message":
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

func (p *helperProcess) waitReady(timeout time.Duration) error {
	select {
	case err := <-p.ready:
		return err
	case <-time.After(timeout):
		return fmt.Errorf("native rtc helper did not become ready within %s", timeout)
	}
}

func (p *helperProcess) stop(timeout time.Duration) error {
	if p.stdin != nil {
		_, _ = io.WriteString(p.stdin, "stop\n")
		_ = p.stdin.Close()
	}

	select {
	case err := <-p.done:
		return err
	case <-time.After(timeout):
		if p.cmd.Process == nil {
			return errors.New("native rtc helper stop timed out")
		}
		_ = p.cmd.Process.Kill()
		select {
		case err := <-p.done:
			return err
		case <-time.After(2 * time.Second):
			return errors.New("native rtc helper kill timed out")
		}
	}
}

func (p *helperProcess) signalReady(err error) {
	p.readyOnce.Do(func() {
		p.ready <- err
	})
}

func ensureHelperBinary() (string, error) {
	executable, err := helperBinaryPath()
	if err != nil {
		return "", err
	}

	source, err := helperSourcePath()
	if err != nil {
		return "", err
	}

	buildScript, err := helperBuildScriptPath()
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

	command := exec.Command("cmd", "/c", buildScript)
	command.Dir = filepath.Dir(buildScript)
	output, err := command.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("build native rtc helper failed: %w\n%s", err, strings.TrimSpace(string(output)))
	}

	return executable, nil
}

func withSDKBin(env []string, sdkBin string) []string {
	pathValue := ""
	filtered := make([]string, 0, len(env)+1)
	for _, entry := range env {
		upper := strings.ToUpper(entry)
		if strings.HasPrefix(upper, "PATH=") {
			separator := strings.Index(entry, "=")
			if separator >= 0 && separator < len(entry)-1 {
				pathValue = entry[separator+1:]
			}
			continue
		}
		filtered = append(filtered, entry)
	}

	if pathValue == "" {
		pathValue = os.Getenv("PATH")
	}

	filtered = append(filtered, "PATH="+sdkBin+";"+pathValue)
	return filtered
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
