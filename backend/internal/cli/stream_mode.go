package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"voice-agent-backend/internal/app"
	"voice-agent-backend/internal/config"
	"voice-agent-backend/internal/model"
)

type streamOptions struct {
	ui       string
	autoOpen bool
	source   string
	target   string
}

func runInteractiveStream(cfg *config.AppConfig, options streamOptions) error {
	runtimeInstance, err := app.NewRuntime(cfg)
	if err != nil {
		return err
	}

	ctx, cancel := signalContext()
	defer cancel()

	serverErrors := make(chan error, 1)
	go func() {
		err := runtimeInstance.Server.ListenAndServe()
		if err == nil || errors.Is(err, http.ErrServerClosed) {
			return
		}
		serverErrors <- err
	}()

	baseURL := "http://127.0.0.1:" + cfg.PortOrDefault()
	if err := waitForServer(ctx, baseURL+"/api/health"); err != nil {
		return err
	}

	task, err := startTask(baseURL, options.source, options.target)
	if err != nil {
		_ = shutdownRuntime(runtimeInstance)
		return err
	}
	activeTaskID := task.TaskID

	if options.ui == "web" || options.ui == "both" {
		browserURL := buildBrowserURL(baseURL, options)
		log.Printf("browser session url: %s", browserURL)
		if options.autoOpen {
			if err := openBrowser(browserURL); err != nil {
				log.Printf("open browser failed: %v", err)
				log.Printf("open this URL manually: %s", browserURL)
			}
		}
	}

	if options.ui == "terminal" || options.ui == "both" {
		renderer := newTerminalRenderer()
		streamURL := baseURL + "/api/voice-chat/stream?taskId=" + url.QueryEscape(activeTaskID)
		taskID, err := renderer.Run(ctx, streamURL)
		if taskID != "" {
			activeTaskID = taskID
		}
		if err != nil && !errors.Is(err, context.Canceled) {
			_ = shutdownRuntime(runtimeInstance)
			return err
		}
	} else {
		select {
		case <-ctx.Done():
		case err := <-serverErrors:
			_ = shutdownRuntime(runtimeInstance)
			return err
		}
	}

	if activeTaskID != "" {
		_ = stopTask(baseURL, activeTaskID)
	}

	return shutdownRuntime(runtimeInstance)
}

func buildBrowserURL(baseURL string, options streamOptions) string {
	query := url.Values{}
	query.Set("sourceLang", options.source)
	query.Set("targetLang", options.target)
	if options.ui == "both" {
		query.Set("view", "full")
	}
	if options.ui == "web" {
		query.Set("view", "full")
	}
	return baseURL + "/?" + query.Encode()
}

func waitForServer(ctx context.Context, healthURL string) error {
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, nil)
		if err != nil {
			return err
		}
		response, err := client.Do(request)
		if err == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return nil
			}
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}

	return fmt.Errorf("backend did not become healthy in time")
}

func shutdownRuntime(runtimeInstance *app.Runtime) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return runtimeInstance.Server.Shutdown(ctx)
}

func openBrowser(targetURL string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("cmd", "/c", "start", "", targetURL).Start()
	case "darwin":
		return exec.Command("open", targetURL).Start()
	default:
		return exec.Command("xdg-open", targetURL).Start()
	}
}

func stopTask(baseURL string, taskID string) error {
	payload := strings.NewReader(fmt.Sprintf(`{"taskId":"%s"}`, taskID))
	request, err := http.NewRequest(http.MethodPost, baseURL+"/api/voice-chat/stop", payload)
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if response.StatusCode >= http.StatusBadRequest {
		raw, _ := io.ReadAll(response.Body)
		return fmt.Errorf("stop task failed: %s", string(raw))
	}
	return nil
}

func startTask(baseURL string, source string, target string) (model.StartTaskResponse, error) {
	payload := strings.NewReader(fmt.Sprintf(`{"sourceLang":"%s","targetLang":"%s"}`, source, target))
	request, err := http.NewRequest(http.MethodPost, baseURL+"/api/voice-chat/start", payload)
	if err != nil {
		return model.StartTaskResponse{}, err
	}
	request.Header.Set("Content-Type", "application/json")

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return model.StartTaskResponse{}, err
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return model.StartTaskResponse{}, err
	}

	if response.StatusCode >= http.StatusBadRequest {
		return model.StartTaskResponse{}, fmt.Errorf("start task failed: %s", string(raw))
	}

	var result model.StartTaskResponse
	if err := json.Unmarshal(raw, &result); err != nil {
		return model.StartTaskResponse{}, err
	}

	return result, nil
}

type terminalRenderer struct {
	lastTaskID                 string
	lastPartialSubtitle        string
	lastPartialTranslation     string
	lastRTCConnected           bool
	hasPrintedRTCState         bool
	sourceLanguage             string
	targetLanguage             string
	printedTaskID              string
	printedSubtitleSegments    map[string]struct{}
	printedTranslationSegments map[string]struct{}
	printedLogIDs              map[string]struct{}
	lastLiveLine               string
	lastLiveLineWidth          int
	liveLineVisible            bool
}

func newTerminalRenderer() *terminalRenderer {
	return &terminalRenderer{
		printedSubtitleSegments:    make(map[string]struct{}),
		printedTranslationSegments: make(map[string]struct{}),
		printedLogIDs:              make(map[string]struct{}),
	}
}

func (r *terminalRenderer) Run(ctx context.Context, streamURL string) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL, nil)
	if err != nil {
		return r.lastTaskID, err
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return r.lastTaskID, err
	}
	defer response.Body.Close()

	if response.StatusCode >= http.StatusBadRequest {
		raw, _ := io.ReadAll(response.Body)
		return r.lastTaskID, fmt.Errorf("session stream failed: %s", string(raw))
	}

	reader := bufio.NewReader(response.Body)
	var dataLines []string

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
				return r.lastTaskID, nil
			}
			return r.lastTaskID, err
		}

		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
			continue
		}
		if line != "" {
			continue
		}

		if len(dataLines) == 0 {
			continue
		}

		var envelope model.SessionEnvelope
		if err := json.Unmarshal([]byte(strings.Join(dataLines, "\n")), &envelope); err == nil {
			r.render(envelope)
		}
		dataLines = dataLines[:0]
	}
}

func (r *terminalRenderer) render(envelope model.SessionEnvelope) {
	switch envelope.Type {
	case "task.started":
		r.finishLiveLine()
		if envelope.Task != nil {
			r.lastTaskID = envelope.Task.TaskID
			r.sourceLanguage = envelope.Task.SourceLanguage
			r.targetLanguage = envelope.Task.TargetLanguage
			r.printedTaskID = envelope.Task.TaskID
			fmt.Printf("[task] running %s -> %s (%s)\n", envelope.Task.SourceLanguage, envelope.Task.TargetLanguage, shortTaskID(envelope.Task.TaskID))
		}
		r.renderState(envelope.State)
	case "task.stopped":
		r.finishLiveLine()
		if envelope.Task != nil {
			r.printedTaskID = envelope.Task.TaskID
			fmt.Printf("[task] stopped %s\n", shortTaskID(envelope.Task.TaskID))
		}
		r.renderState(envelope.State)
	case "event":
		if envelope.Event == nil {
			return
		}
		r.renderState(envelope.State)
	case "snapshot", "state":
		r.renderState(envelope.State)
	}
}

func (r *terminalRenderer) renderState(state *model.TranslationState) {
	if state == nil {
		return
	}
	if state.Task != nil {
		r.lastTaskID = state.Task.TaskID
		r.sourceLanguage = state.Task.SourceLanguage
		r.targetLanguage = state.Task.TargetLanguage
		if r.printedTaskID != state.Task.TaskID {
			r.finishLiveLine()
			r.printedTaskID = state.Task.TaskID
			fmt.Printf("[task] running %s -> %s (%s)\n", state.Task.SourceLanguage, state.Task.TargetLanguage, shortTaskID(state.Task.TaskID))
		}
	}
	if !r.hasPrintedRTCState || r.lastRTCConnected != state.RTCConnected {
		r.finishLiveLine()
		r.hasPrintedRTCState = true
		r.lastRTCConnected = state.RTCConnected
		if state.RTCConnected {
			fmt.Println("[rtc] connected")
		} else {
			fmt.Println("[rtc] disconnected")
		}
	}
	if state.PartialSubtitle != "" && state.PartialSubtitle != r.lastPartialSubtitle {
		r.lastPartialSubtitle = state.PartialSubtitle
	}
	if state.PartialTranslation != "" && state.PartialTranslation != r.lastPartialTranslation {
		r.lastPartialTranslation = state.PartialTranslation
	}
	r.renderLiveLine(state)
	for _, line := range state.FinalSubtitles {
		if _, ok := r.printedSubtitleSegments[line.SegmentID]; ok {
			continue
		}
		r.finishLiveLine()
		r.printedSubtitleSegments[line.SegmentID] = struct{}{}
		fmt.Printf("%s# %s\n", transcriptLabelZh(r.sourceLanguage, "原文"), line.Text)
	}
	for _, line := range state.Translations {
		if _, ok := r.printedTranslationSegments[line.SegmentID]; ok {
			continue
		}
		r.finishLiveLine()
		r.printedTranslationSegments[line.SegmentID] = struct{}{}
		fmt.Printf("%s# %s\n", translationLabelZh(r.targetLanguage, "译文"), line.Text)
	}
	for _, item := range state.Logs {
		if _, ok := r.printedLogIDs[item.ID]; ok {
			continue
		}
		r.printedLogIDs[item.ID] = struct{}{}
		if !shouldPrintTerminalLog(item.Level) && !shouldPrintInfoTerminalLog(item.Message) {
			continue
		}
		r.finishLiveLine()
		if strings.TrimSpace(item.Detail) != "" {
			fmt.Printf("[log:%s] %s: %s\n", item.Level, item.Message, item.Detail)
			continue
		}
		fmt.Printf("[log:%s] %s\n", item.Level, item.Message)
	}
	if state.PartialSubtitle == "" && state.PartialTranslation == "" {
		r.lastPartialSubtitle = ""
		r.lastPartialTranslation = ""
		r.clearLiveLine()
	}
}

func shortTaskID(taskID string) string {
	if len(taskID) <= 8 {
		return taskID
	}
	return taskID[:8]
}

func (r *terminalRenderer) renderLiveLine(state *model.TranslationState) {
	parts := make([]string, 0, 2)
	if state.PartialSubtitle != "" {
		parts = append(parts, transcriptLabelZh(r.sourceLanguage, "原文")+"> "+state.PartialSubtitle)
	}
	if state.PartialTranslation != "" {
		parts = append(parts, translationLabelZh(r.targetLanguage, "译文")+"> "+state.PartialTranslation)
	}

	if len(parts) == 0 {
		r.clearLiveLine()
		return
	}

	line := strings.Join(parts, " | ")
	if line == r.lastLiveLine && r.liveLineVisible {
		return
	}

	padding := 0
	width := displayWidth(line)
	if r.lastLiveLineWidth > width {
		padding = r.lastLiveLineWidth - width
	}

	fmt.Printf("\r%s%s", line, strings.Repeat(" ", padding))
	r.lastLiveLine = line
	r.lastLiveLineWidth = width
	r.liveLineVisible = true
}

func (r *terminalRenderer) finishLiveLine() {
	if !r.liveLineVisible {
		return
	}

	fmt.Print("\n")
	r.liveLineVisible = false
	r.lastLiveLine = ""
	r.lastLiveLineWidth = 0
}

func (r *terminalRenderer) clearLiveLine() {
	if !r.liveLineVisible {
		return
	}

	fmt.Printf("\r%s\r", strings.Repeat(" ", r.lastLiveLineWidth))
	r.liveLineVisible = false
	r.lastLiveLine = ""
	r.lastLiveLineWidth = 0
}

func displayWidth(value string) int {
	width := 0
	for _, r := range value {
		if r <= 127 {
			width += 1
			continue
		}
		width += 2
	}
	return width
}

func transcriptLabelZh(code string, fallback string) string {
	return languageNameZh(code, fallback) + "原文"
}

func translationLabelZh(code string, fallback string) string {
	return languageNameZh(code, fallback) + "译文"
}

func languageNameZh(code string, fallback string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "zh", "zh-cn", "zh-hans":
		return "中文"
	case "en", "en-us", "en-gb":
		return "英文"
	case "ja", "ja-jp", "jp":
		return "日文"
	case "es", "es-es", "es-mx", "es-419":
		return "西文"
	default:
		if strings.TrimSpace(code) == "" {
			return fallback
		}
		return code
	}
}

func shouldPrintTerminalLog(level string) bool {
	normalized := strings.ToLower(strings.TrimSpace(level))
	return normalized != "info"
}

func shouldPrintInfoTerminalLog(message string) bool {
	switch strings.ToLower(strings.TrimSpace(message)) {
	case "first remote audio frame received",
		"remote audio state changed",
		"audio subscribe state changed",
		"remote user joined",
		"remote user left",
		"remote user publish audio",
		"explicit subscribe audio",
		"set audio scenario",
		"set playback volume",
		"set remote room playback volume":
		return true
	default:
		return false
	}
}
