package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"voice-agent-backend/internal/app"
	"voice-agent-backend/internal/config"
	"voice-agent-backend/internal/model"
)

func runInteractiveStream(cfg *config.AppConfig, source string, target string) error {
	runtimeInstance, err := app.NewRuntime(cfg)
	if err != nil {
		return err
	}

	ctx, cancel := signalContext()
	defer cancel()

	listener, err := net.Listen("tcp", runtimeInstance.Server.Addr)
	if err != nil {
		_ = shutdownRuntime(runtimeInstance)
		return fmt.Errorf("listen on %s failed: %w", runtimeInstance.Server.Addr, err)
	}

	serverErrors := make(chan error, 1)
	go func() {
		err := runtimeInstance.Server.Serve(listener)
		if err == nil || errors.Is(err, http.ErrServerClosed) {
			return
		}
		serverErrors <- err
	}()

	baseURL := "http://127.0.0.1:" + cfg.PortOrDefault()
	if err := waitForServer(ctx, baseURL+"/api/health", serverErrors); err != nil {
		_ = shutdownRuntime(runtimeInstance)
		return err
	}

	task, err := startTask(baseURL, source, target)
	if err != nil {
		_ = shutdownRuntime(runtimeInstance)
		return err
	}
	activeTaskID := task.TaskID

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

	select {
	case err := <-serverErrors:
		_ = shutdownRuntime(runtimeInstance)
		return err
	default:
	}

	if activeTaskID != "" {
		_ = stopTask(baseURL, activeTaskID)
	}

	return shutdownRuntime(runtimeInstance)
}

func waitForServer(ctx context.Context, healthURL string, serverErrors <-chan error) error {
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-serverErrors:
			return err
		default:
		}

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
		case err := <-serverErrors:
			return err
		case <-time.After(300 * time.Millisecond):
		}
	}

	select {
	case err := <-serverErrors:
		return err
	default:
	}

	return fmt.Errorf("backend did not become healthy in time")
}

func shutdownRuntime(runtimeInstance *app.Runtime) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return runtimeInstance.Server.Shutdown(ctx)
}

func stopTask(baseURL string, taskID string) error {
	return postJSON(baseURL+"/api/voice-chat/stop", map[string]string{
		"taskId": taskID,
	}, nil, "stop task")
}

func startTask(baseURL string, source string, target string) (model.StartTaskResponse, error) {
	var result model.StartTaskResponse
	err := postJSON(baseURL+"/api/voice-chat/start", map[string]string{
		"sourceLang": source,
		"targetLang": target,
	}, &result, "start task")
	if err != nil {
		return model.StartTaskResponse{}, err
	}

	return result, nil
}

func postJSON(endpoint string, payload any, result any, action string) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	request, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return err
	}

	if response.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("%s failed: %s", action, string(raw))
	}
	if result == nil {
		return nil
	}

	return json.Unmarshal(raw, result)
}

type terminalRenderer struct {
	lastTaskID                 string
	lastPartialSubtitle        string
	lastPartialTranslation     string
	lastPartialSubtitleID      string
	lastPartialTranslationID   string
	lastRTCConnected           bool
	hasPrintedRTCState         bool
	sourceLanguage             string
	targetLanguage             string
	printedTaskID              string
	printedSubtitleSegments    map[string]string
	printedTranslationSegments map[string]string
	printedLogIDs              map[string]struct{}
	lastLiveLine               string
	lastLiveLineWidth          int
	liveLineVisible            bool
	liveLineMaxWidth           int
}

func newTerminalRenderer() *terminalRenderer {
	return &terminalRenderer{
		printedSubtitleSegments:    make(map[string]string),
		printedTranslationSegments: make(map[string]string),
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
	for _, line := range state.FinalSubtitles {
		if printedText, ok := r.printedSubtitleSegments[line.SegmentID]; ok && printedText == line.Text {
			continue
		}
		r.finishLiveLine()
		r.printedSubtitleSegments[line.SegmentID] = line.Text
		fmt.Printf("%s# %s\n", transcriptLabelZh(r.sourceLanguage, "原文"), line.Text)
	}
	for _, line := range state.Translations {
		if printedText, ok := r.printedTranslationSegments[line.SegmentID]; ok && printedText == line.Text {
			continue
		}
		r.finishLiveLine()
		r.printedTranslationSegments[line.SegmentID] = line.Text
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
		r.lastPartialSubtitleID = ""
		r.lastPartialTranslationID = ""
		r.clearLiveLine()
		return
	}
	if state.PartialSubtitle == r.lastPartialSubtitle &&
		state.PartialTranslation == r.lastPartialTranslation &&
		state.PartialSubtitleSegmentID == r.lastPartialSubtitleID &&
		state.PartialTranslationSegmentID == r.lastPartialTranslationID {
		return
	}
	r.lastPartialSubtitle = state.PartialSubtitle
	r.lastPartialTranslation = state.PartialTranslation
	r.lastPartialSubtitleID = state.PartialSubtitleSegmentID
	r.lastPartialTranslationID = state.PartialTranslationSegmentID
	r.renderLiveLine(state)
}

func shortTaskID(taskID string) string {
	if len(taskID) <= 8 {
		return taskID
	}
	return taskID[:8]
}

func (r *terminalRenderer) renderLiveLine(state *model.TranslationState) {
	line := r.liveLineText(state)
	if line == "" {
		r.clearLiveLine()
		return
	}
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

func (r *terminalRenderer) liveLineText(state *model.TranslationState) string {
	parts := r.liveLineParts(state)
	if len(parts) == 0 {
		return ""
	}
	if len(parts) == 1 {
		return clipMiddleDisplayWidth(parts[0], r.liveLineWidthLimit())
	}

	separator := " | "
	separatorWidth := displayWidth(separator)
	limit := r.liveLineWidthLimit()
	if limit <= separatorWidth {
		return clipMiddleDisplayWidth(strings.Join(parts, separator), limit)
	}

	leftBudget := (limit - separatorWidth) / 2
	rightBudget := limit - separatorWidth - leftBudget
	return clipMiddleDisplayWidth(parts[0], leftBudget) + separator + clipMiddleDisplayWidth(parts[1], rightBudget)
}

func (r *terminalRenderer) liveLineParts(state *model.TranslationState) []string {
	parts := make([]string, 0, 2)
	showSubtitle := shouldShowTerminalPartial(state.PartialSubtitle, state.PartialSubtitleSegmentID, state.FinalSubtitles)
	if showSubtitle {
		parts = append(parts, transcriptLabelZh(r.sourceLanguage, "原文")+"> "+state.PartialSubtitle)
	}

	showTranslation := shouldShowTerminalPartial(state.PartialTranslation, state.PartialTranslationSegmentID, state.Translations)
	if showTranslation {
		sameSegment := !showSubtitle ||
			state.PartialSubtitle == "" ||
			state.PartialSubtitleSegmentID == "" ||
			state.PartialSubtitleSegmentID == state.PartialTranslationSegmentID
		if sameSegment {
			parts = append(parts, translationLabelZh(r.targetLanguage, "译文")+"> "+state.PartialTranslation)
		}
	}

	return parts
}

func (r *terminalRenderer) liveLineWidthLimit() int {
	if r.liveLineMaxWidth > 0 {
		return r.liveLineMaxWidth
	}
	return 72
}

func shouldShowTerminalPartial(partialText string, partialSegmentID string, finals []model.TranscriptLine) bool {
	partialText = strings.TrimSpace(partialText)
	if partialText == "" {
		return false
	}

	for _, line := range finals {
		if partialSegmentID != "" && line.SegmentID == partialSegmentID {
			return false
		}
		if finalCoversPartial(line.Text, partialText) {
			return false
		}
	}

	return true
}

func finalCoversPartial(finalText string, partialText string) bool {
	finalText = strings.TrimSpace(finalText)
	partialText = strings.TrimSpace(partialText)
	if finalText == "" || partialText == "" {
		return false
	}
	if finalText == partialText {
		return true
	}
	return strings.HasPrefix(finalText, partialText) || strings.HasPrefix(partialText, finalText)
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

func clipMiddleDisplayWidth(value string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if displayWidth(value) <= maxWidth {
		return value
	}

	const ellipsis = "..."
	if maxWidth <= displayWidth(ellipsis) {
		return takePrefixByDisplayWidth(value, maxWidth)
	}

	remaining := maxWidth - displayWidth(ellipsis)
	headWidth := remaining / 2
	tailWidth := remaining - headWidth
	return takePrefixByDisplayWidth(value, headWidth) + ellipsis + takeSuffixByDisplayWidth(value, tailWidth)
}

func takePrefixByDisplayWidth(value string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}

	width := 0
	var builder strings.Builder
	for _, r := range value {
		runeWidth := 1
		if r > 127 {
			runeWidth = 2
		}
		if width+runeWidth > maxWidth {
			break
		}
		builder.WriteRune(r)
		width += runeWidth
	}
	return builder.String()
}

func takeSuffixByDisplayWidth(value string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}

	type runePart struct {
		value string
		width int
	}

	parts := make([]runePart, 0, len(value))
	for _, r := range value {
		partWidth := 1
		if r > 127 {
			partWidth = 2
		}
		parts = append(parts, runePart{
			value: string(r),
			width: partWidth,
		})
	}

	width := 0
	selected := make([]string, 0, len(parts))
	for index := len(parts) - 1; index >= 0; index-- {
		if width+parts[index].width > maxWidth {
			break
		}
		selected = append(selected, parts[index].value)
		width += parts[index].width
	}

	var builder strings.Builder
	for index := len(selected) - 1; index >= 0; index-- {
		builder.WriteString(selected[index])
	}
	return builder.String()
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
