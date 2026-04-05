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

func NewTranslationState() TranslationState {
	return TranslationState{
		MicVAD:         -1,
		FinalSubtitles: []TranscriptLine{},
		Translations:   []TranscriptLine{},
		Logs:           []LogEntry{},
	}
}

func ApplyNormalizedEvent(state *TranslationState, event NormalizedEvent) {
	if event.Kind == "conv" {
		AppendLog(state, convLevel(event.Phase), event.Text, "")
		return
	}

	if event.Kind == "subtitle" {
		applyTranscript(event, transcriptTarget{
			getPartial: func() string {
				return state.PartialSubtitle
			},
			getPartialSegmentID: func() string {
				return state.PartialSubtitleSegmentID
			},
			setPartial: func(value string, segmentID string) {
				state.PartialSubtitle = value
				state.PartialSubtitleSegmentID = segmentID
			},
			list: &state.FinalSubtitles,
		})

		if event.Phase == "final" && state.PartialTranslation != "" && !hasSegment(state.Translations, event.SegmentID) {
			state.Translations = append(state.Translations, TranscriptLine{
				SegmentID: fallbackSegmentID(event.SegmentID, event.Timestamp),
				Text:      state.PartialTranslation,
				Seq:       event.Seq,
			})
			state.PartialTranslation = ""
			state.PartialTranslationSegmentID = ""
		}
		return
	}

	if event.Kind == "translation" {
		applyTranscript(event, transcriptTarget{
			getPartial: func() string {
				return state.PartialTranslation
			},
			getPartialSegmentID: func() string {
				return state.PartialTranslationSegmentID
			},
			setPartial: func(value string, segmentID string) {
				state.PartialTranslation = value
				state.PartialTranslationSegmentID = segmentID
			},
			list: &state.Translations,
		})
	}
}

type transcriptTarget struct {
	getPartial          func() string
	getPartialSegmentID func() string
	setPartial          func(value string, segmentID string)
	list                *[]TranscriptLine
}

func applyTranscript(event NormalizedEvent, target transcriptTarget) {
	if event.Phase == "partial" {
		target.setPartial(event.Text, event.SegmentID)
		return
	}

	if !hasSegment(*target.list, event.SegmentID) {
		*target.list = append(*target.list, TranscriptLine{
			SegmentID: fallbackSegmentID(event.SegmentID, event.Timestamp),
			Text:      event.Text,
			Seq:       event.Seq,
		})
	}

	if target.getPartial() == event.Text || (target.getPartialSegmentID() != "" && target.getPartialSegmentID() == event.SegmentID) {
		target.setPartial("", "")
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
	if phase == "error" {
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
