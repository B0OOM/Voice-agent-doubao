package model

import (
	"fmt"
	"strconv"
	"time"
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

// NewTranslationState 创建一个新的会话状态，并补齐前端依赖的默认值。
func NewTranslationState() TranslationState {
	return TranslationState{
		MicVAD:         -1,
		FinalSubtitles: []TranscriptLine{},
		Translations:   []TranscriptLine{},
		Logs:           []LogEntry{},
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
	applyTranscriptEvent(
		event,
		&state.PartialSubtitle,
		&state.PartialSubtitleSegmentID,
		&state.FinalSubtitles,
	)
	compensateFinalTranslation(state, event)
}

// applyTranslationEvent 更新译文状态。
func applyTranslationEvent(state *TranslationState, event NormalizedEvent) {
	applyTranscriptEvent(
		event,
		&state.PartialTranslation,
		&state.PartialTranslationSegmentID,
		&state.Translations,
	)
}

// applyTranscriptEvent 统一处理 partial/final 文本事件。
func applyTranscriptEvent(event NormalizedEvent, partialText *string, partialSegmentID *string, lines *[]TranscriptLine) {
	if event.Phase == EventPhasePartial {
		setPartialText(partialText, partialSegmentID, event.Text, event.SegmentID)
		return
	}

	if !hasSegment(*lines, event.SegmentID) {
		*lines = append(*lines, TranscriptLine{
			SegmentID: fallbackSegmentID(event.SegmentID, event.Timestamp),
			Text:      event.Text,
			Seq:       event.Seq,
		})
	}

	if matchesPartialText(*partialText, *partialSegmentID, event) {
		setPartialText(partialText, partialSegmentID, "", "")
	}
}

// compensateFinalTranslation 在原文 final 先到时，用当前译文 partial 补齐最终译文。
func compensateFinalTranslation(state *TranslationState, event NormalizedEvent) {
	if event.Kind != EventKindSubtitle || event.Phase != EventPhaseFinal {
		return
	}
	if state.PartialTranslation == "" || hasSegment(state.Translations, event.SegmentID) {
		return
	}

	state.Translations = append(state.Translations, TranscriptLine{
		SegmentID: fallbackSegmentID(event.SegmentID, event.Timestamp),
		Text:      state.PartialTranslation,
		Seq:       event.Seq,
	})
	state.PartialTranslation = ""
	state.PartialTranslationSegmentID = ""
}

// setPartialText 更新当前 partial 文本和对应分段 ID。
func setPartialText(partialText *string, partialSegmentID *string, text string, segmentID string) {
	*partialText = text
	*partialSegmentID = segmentID
}

// matchesPartialText 判断 final 事件是否对应当前 partial。
func matchesPartialText(partialText string, partialSegmentID string, event NormalizedEvent) bool {
	return partialText == event.Text || (partialSegmentID != "" && partialSegmentID == event.SegmentID)
}

// TaskToStartTaskResponse 把内部任务状态转换成前端使用的任务信息。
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
func fallbackSegmentID(segmentID string, timestamp int64) string {
	if segmentID != "" {
		return segmentID
	}
	return strconv.FormatInt(timestamp, 10)
}

// NowMillis 返回当前毫秒时间戳。
func NowMillis() int64 {
	return time.Now().UnixMilli()
}
