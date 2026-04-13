package model

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type NormalizedEvent struct {
	TaskID       string `json:"taskId" binding:"required"`
	Kind         string `json:"kind" binding:"required"`
	Phase        string `json:"phase" binding:"required"`
	Text         string `json:"text" binding:"required"`
	SegmentID    string `json:"segmentId,omitempty"`
	Seq          int    `json:"seq,omitempty"`
	Timestamp    int64  `json:"timestamp"`
	SourceUserID string `json:"sourceUserId,omitempty"`
	Language     string `json:"language,omitempty"`
}

type TranscriptLine struct {
	SegmentID string `json:"segmentId"`
	Text      string `json:"text"`
	Seq       int    `json:"seq"`
}

type LogEntry struct {
	ID        string `json:"id"`
	Level     string `json:"level"`
	Message   string `json:"message"`
	Detail    string `json:"detail,omitempty"`
	Timestamp int64  `json:"timestamp"`
}

// TranslationState 是后端对外广播的聚合会话状态。
type TranslationState struct {
	RTCConnected                bool               `json:"rtcConnected"`
	MicLevel                    int                `json:"micLevel"`
	MicVAD                      int                `json:"micVad"`
	Task                        *StartTaskResponse `json:"task,omitempty"`
	PartialSubtitle             string             `json:"partialSubtitle"`
	PartialTranslation          string             `json:"partialTranslation"`
	PartialSubtitleSegmentID    string             `json:"partialSubtitleSegmentId"`
	PartialTranslationSegmentID string             `json:"partialTranslationSegmentId"`
	FinalSubtitles              []TranscriptLine   `json:"finalSubtitles"`
	Translations                []TranscriptLine   `json:"translations"`
	Logs                        []LogEntry         `json:"logs"`
	PendingSubtitleTexts        map[string]string  `json:"-"`
	PendingTranslationTexts     map[string]string  `json:"-"`
}

type SessionEnvelope struct {
	Type      string            `json:"type"`
	Task      *TaskStatus       `json:"task,omitempty"`
	Event     *NormalizedEvent  `json:"event,omitempty"`
	State     *TranslationState `json:"state,omitempty"`
	Timestamp int64             `json:"timestamp"`
}

const (
	EventKindConv        = "conv"
	EventKindSubtitle    = "subtitle"
	EventKindTranslation = "translation"

	EventPhasePartial = "partial"
	EventPhaseFinal   = "final"
	EventPhaseError   = "error"

	SessionTypeSnapshot = "snapshot"
	SessionTypeState    = "state"
	SessionTypeEvent    = "event"
)

// NewTranslationState 创建一个新的会话状态，并补齐会话默认值。
func NewTranslationState() TranslationState {
	return TranslationState{
		MicVAD:                  -1,
		FinalSubtitles:          []TranscriptLine{},
		Translations:            []TranscriptLine{},
		Logs:                    []LogEntry{},
		PendingSubtitleTexts:    map[string]string{},
		PendingTranslationTexts: map[string]string{},
	}
}

// ApplyNormalizedEvent 把统一事件写入当前会话状态。
func ApplyNormalizedEvent(state *TranslationState, event NormalizedEvent) {
	switch event.Kind {
	case EventKindConv:
		AppendLog(state, convLevel(event.Phase), event.Text, "")
	case EventKindSubtitle:
		applySubtitleEvent(state, event)
	case EventKindTranslation:
		applyTranslationEvent(state, event)
	}
}

// applySubtitleEvent 更新原文字幕状态，并在需要时补齐最终译文。
func applySubtitleEvent(state *TranslationState, event NormalizedEvent) {
	ensurePendingMaps(state)
	applyTranscriptEvent(
		event,
		&state.PartialSubtitle,
		&state.PartialSubtitleSegmentID,
		state.PendingSubtitleTexts,
		&state.FinalSubtitles,
	)
	compensateFinalTranslation(state, event)
}

// applyTranslationEvent 更新译文状态。
func applyTranslationEvent(state *TranslationState, event NormalizedEvent) {
	ensurePendingMaps(state)
	applyTranscriptEvent(
		event,
		&state.PartialTranslation,
		&state.PartialTranslationSegmentID,
		state.PendingTranslationTexts,
		&state.Translations,
	)
}

// applyTranscriptEvent 统一处理 partial/final 文本事件。
func applyTranscriptEvent(event NormalizedEvent, partialText *string, partialSegmentID *string, pendingTexts map[string]string, lines *[]TranscriptLine) {
	segmentID := resolvedSegmentID(event)

	if event.Phase == EventPhasePartial {
		pendingText := rememberPendingText(pendingTexts, segmentID, event.Text)
		setPartialText(partialText, partialSegmentID, pendingText, segmentID)
		return
	}

	finalText := chooseFinalText(event.Text, pendingTexts[segmentID])
	upsertTranscriptLine(lines, segmentID, finalText, event.Seq)
	clearPendingText(partialText, partialSegmentID, pendingTexts, segmentID)
}

// compensateFinalTranslation 在原文 final 先到时，用当前译文 partial 补齐最终译文。
func compensateFinalTranslation(state *TranslationState, event NormalizedEvent) {
	if event.Kind != EventKindSubtitle || event.Phase != EventPhaseFinal {
		return
	}
	ensurePendingMaps(state)

	segmentID := resolvedSegmentID(event)
	pendingText := state.PendingTranslationTexts[segmentID]
	if pendingText == "" {
		return
	}

	if hasSegment(state.Translations, segmentID) {
		return
	}

	upsertTranscriptLine(&state.Translations, segmentID, pendingText, event.Seq)
	clearPendingText(&state.PartialTranslation, &state.PartialTranslationSegmentID, state.PendingTranslationTexts, segmentID)
}

// setPartialText 更新当前 partial 文本和对应分段 ID。
func setPartialText(partialText *string, partialSegmentID *string, text string, segmentID string) {
	*partialText = text
	*partialSegmentID = segmentID
}

// TaskToStartTaskResponse 把内部任务状态转换成对外返回的任务信息。
func TaskToStartTaskResponse(task TaskStatus) *StartTaskResponse {
	return &StartTaskResponse{
		TaskID:         task.TaskID,
		RoomID:         task.RoomID,
		UserID:         task.UserID,
		AIUserID:       task.AIUserID,
		SourceLanguage: task.SourceLanguage,
		TargetLanguage: task.TargetLanguage,
		Status:         task.Status,
	}
}

// hasSegment 判断某个分段是否已经写入最终列表，避免重复追加。
func hasSegment(lines []TranscriptLine, segmentID string) bool {
	for _, line := range lines {
		if line.SegmentID == segmentID {
			return true
		}
	}
	return false
}

// upsertTranscriptLine 按分段写入最终文本；如果同一分段后续有更完整版本，就直接覆盖。
func upsertTranscriptLine(lines *[]TranscriptLine, segmentID string, text string, seq int) {
	for index := range *lines {
		if (*lines)[index].SegmentID != segmentID {
			continue
		}
		(*lines)[index].Text = preferMoreCompleteText(text, (*lines)[index].Text)
		if (*lines)[index].Seq == 0 {
			(*lines)[index].Seq = seq
		}
		return
	}

	*lines = append(*lines, TranscriptLine{
		SegmentID: segmentID,
		Text:      text,
		Seq:       seq,
	})
}

// ensurePendingMaps 确保内部 pending map 已初始化。
func ensurePendingMaps(state *TranslationState) {
	if state.PendingSubtitleTexts == nil {
		state.PendingSubtitleTexts = map[string]string{}
	}
	if state.PendingTranslationTexts == nil {
		state.PendingTranslationTexts = map[string]string{}
	}
}

// rememberPendingText 记录某个分段的最新 partial，并尽量保留更完整的一版。
func rememberPendingText(pendingTexts map[string]string, segmentID string, text string) string {
	pendingText := preferMoreCompleteText(text, pendingTexts[segmentID])
	pendingTexts[segmentID] = pendingText
	return pendingText
}

// clearPendingText 清掉某个分段的 pending 文本；如果它正好在当前展示行上，也一起清掉。
func clearPendingText(partialText *string, partialSegmentID *string, pendingTexts map[string]string, segmentID string) {
	delete(pendingTexts, segmentID)
	if *partialSegmentID == segmentID {
		setPartialText(partialText, partialSegmentID, "", "")
	}
}

// AppendLog 往状态里头插一条日志，并限制最大日志数量。
func AppendLog(state *TranslationState, level string, message string, detail string) {
	state.Logs = append([]LogEntry{
		{
			ID:        fmt.Sprintf("%d-%d", NowMillis(), len(message)),
			Level:     level,
			Message:   message,
			Detail:    detail,
			Timestamp: NowMillis(),
		},
	}, state.Logs...)

	if len(state.Logs) > 120 {
		state.Logs = state.Logs[:120]
	}
}

// convLevel 把会话状态事件映射成日志等级。
func convLevel(phase string) string {
	if phase == EventPhaseError {
		return "error"
	}
	return "info"
}

// fallbackSegmentID 在上游缺少 segmentID 时，用时间戳兜底。
func resolvedSegmentID(event NormalizedEvent) string {
	return fallbackSegmentID(event.SegmentID, event.Seq, event.Timestamp)
}

// fallbackSegmentID 在上游缺少 segmentID 时，优先用 seq，再退回时间戳兜底。
func fallbackSegmentID(segmentID string, seq int, timestamp int64) string {
	if segmentID != "" {
		return segmentID
	}
	if seq > 0 {
		return strconv.Itoa(seq)
	}
	if timestamp == 0 {
		return ""
	}
	return strconv.FormatInt(timestamp, 10)
}

// chooseFinalText 选择当前 final 应该落库的文本，尽量保留更完整的一版。
func chooseFinalText(finalText string, pendingText string) string {
	if pendingText == "" {
		return strings.TrimSpace(finalText)
	}
	if sameTranscriptFamily(pendingText, finalText) {
		return preferMoreCompleteText(finalText, pendingText)
	}
	return strings.TrimSpace(finalText)
}

// sameTranscriptFamily 判断两段文本是否更像同一段内容的不同增量版本。
func sameTranscriptFamily(left string, right string) bool {
	left = strings.TrimSpace(left)
	right = strings.TrimSpace(right)
	if left == "" || right == "" {
		return false
	}
	if left == right {
		return true
	}
	return strings.HasPrefix(left, right) || strings.HasPrefix(right, left)
}

// preferMoreCompleteText 默认优先用最新文本，但如果两段只是前后缀关系，就保留更完整的一版。
func preferMoreCompleteText(latest string, existing string) string {
	latest = strings.TrimSpace(latest)
	existing = strings.TrimSpace(existing)
	switch {
	case latest == "":
		return existing
	case existing == "":
		return latest
	case sameTranscriptFamily(latest, existing):
		if utf8.RuneCountInString(existing) > utf8.RuneCountInString(latest) {
			return existing
		}
		return latest
	default:
		return latest
	}
}

// NowMillis 返回当前毫秒时间戳。
func NowMillis() int64 {
	return time.Now().UnixMilli()
}
