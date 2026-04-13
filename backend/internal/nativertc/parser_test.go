package nativertc

import (
	"encoding/binary"
	"encoding/json"
	"testing"

	"voice-agent-backend/internal/model"
)

func TestNormalizeBinaryMessageTreatsItemTextAsSubtitleWhenTranslationFieldExists(t *testing.T) {
	payload, err := json.Marshal(subtitlePayload{
		Data: []subtitleItem{
			{
				Text:        "中文原文",
				Translation: "English translation",
				Language:    "zh",
				Mode:        1,
				Sequence:    7,
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}

	events := normalizeBinaryMessage(makeTLVPacket("subv", payload), "task-1", "user-1", 123)
	if len(events) != 2 {
		t.Fatalf("expected subtitle and translation events, got %d", len(events))
	}
	if events[0].Kind != model.EventKindSubtitle {
		t.Fatalf("expected item text to stay subtitle, got %q", events[0].Kind)
	}
	if events[0].Text != "中文原文" {
		t.Fatalf("unexpected subtitle text: %q", events[0].Text)
	}
	if events[1].Kind != model.EventKindTranslation {
		t.Fatalf("expected translation event, got %q", events[1].Kind)
	}
	if events[1].Text != "English translation" {
		t.Fatalf("unexpected translation text: %q", events[1].Text)
	}
}

func TestNormalizeBinaryMessageUsesDistinctFallbackSegmentIDsForMultipleItems(t *testing.T) {
	payload, err := json.Marshal(subtitlePayload{
		Data: []subtitleItem{
			{Text: "first sentence"},
			{Text: "second sentence"},
		},
	})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}

	events := normalizeBinaryMessage(makeTLVPacket("subv", payload), "task-1", "user-1", 456)
	if len(events) != 2 {
		t.Fatalf("expected 2 subtitle events, got %d", len(events))
	}
	if events[0].SegmentID == events[1].SegmentID {
		t.Fatalf("expected distinct fallback segment ids, got %q", events[0].SegmentID)
	}
	if events[0].SegmentID != "456-0" {
		t.Fatalf("unexpected first segment id: %q", events[0].SegmentID)
	}
	if events[1].SegmentID != "456-1" {
		t.Fatalf("unexpected second segment id: %q", events[1].SegmentID)
	}
}

func makeTLVPacket(packetType string, payload []byte) []byte {
	buffer := make([]byte, 8+len(payload))
	copy(buffer[:4], []byte(packetType))
	binary.BigEndian.PutUint32(buffer[4:8], uint32(len(payload)))
	copy(buffer[8:], payload)
	return buffer
}
