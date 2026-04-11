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

func NewTranslationState() TranslationState {
	return TranslationState{
		MicVAD:         -1,
		FinalSubtitles: []TranscriptLine{},
		Translations:   []TranscriptLine{},
		Logs:           []LogEntry{},
	}
}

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

type transcriptBuffer struct {
	partialText      *string
	partialSegmentID *string
	lines            *[]TranscriptLine
}

func applySubtitleEvent(state *TranslationState, event NormalizedEvent) {
	applyTranscriptEvent(event, subtitleBuffer(state))
	compensateFinalTranslation(state, event)
}

func applyTranslationEvent(state *TranslationState, event NormalizedEvent) {
	applyTranscriptEvent(event, translationBuffer(state))
}

func subtitleBuffer(state *TranslationState) transcriptBuffer {
	return transcriptBuffer{
		partialText:      &state.PartialSubtitle,
		partialSegmentID: &state.PartialSubtitleSegmentID,
		lines:            &state.FinalSubtitles,
	}
}

func translationBuffer(state *TranslationState) transcriptBuffer {
	return transcriptBuffer{
		partialText:      &state.PartialTranslation,
		partialSegmentID: &state.PartialTranslationSegmentID,
		lines:            &state.Translations,
	}
}

func applyTranscriptEvent(event NormalizedEvent, buffer transcriptBuffer) {
	if event.Phase == EventPhasePartial {
		buffer.setPartial(event.Text, event.SegmentID)
		return
	}

	if !hasSegment(*buffer.lines, event.SegmentID) {
		*buffer.lines = append(*buffer.lines, TranscriptLine{
			SegmentID: fallbackSegmentID(event.SegmentID, event.Timestamp),
			Text:      event.Text,
			Seq:       event.Seq,
		})
	}

	if buffer.matchesPartial(event) {
		buffer.clearPartial()
	}
}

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

func (b transcriptBuffer) setPartial(text string, segmentID string) {
	*b.partialText = text
	*b.partialSegmentID = segmentID
}

func (b transcriptBuffer) clearPartial() {
	b.setPartial("", "")
}

func (b transcriptBuffer) matchesPartial(event NormalizedEvent) bool {
	return *b.partialText == event.Text || (*b.partialSegmentID != "" && *b.partialSegmentID == event.SegmentID)
}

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

func hasSegment(lines []TranscriptLine, segmentID string) bool {
	for _, line := range lines {
		if line.SegmentID == segmentID {
			return true
		}
	}
	return false
}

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

func convLevel(phase string) string {
	if phase == EventPhaseError {
		return "error"
	}
	return "info"
}

func fallbackSegmentID(segmentID string, timestamp int64) string {
	if segmentID != "" {
		return segmentID
	}
	return strconv.FormatInt(timestamp, 10)
}

func NowMillis() int64 {
	return time.Now().UnixMilli()
}
