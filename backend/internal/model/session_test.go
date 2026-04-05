package model

import "testing"

func TestApplyNormalizedEventClearsPartialTranslationWhenFinalSegmentMatches(t *testing.T) {
	state := NewTranslationState()

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      "translation",
		Phase:     "partial",
		Text:      "レルについて話して",
		SegmentID: "seg-1",
	})

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      "translation",
		Phase:     "final",
		Text:      "レルについて話して。",
		SegmentID: "seg-1",
	})

	if state.PartialTranslation != "" {
		t.Fatalf("expected partial translation to be cleared, got %q", state.PartialTranslation)
	}
	if state.PartialTranslationSegmentID != "" {
		t.Fatalf("expected partial translation segment id to be cleared, got %q", state.PartialTranslationSegmentID)
	}
	if len(state.Translations) != 1 {
		t.Fatalf("expected one final translation, got %d", len(state.Translations))
	}
	if state.Translations[0].Text != "レルについて話して。" {
		t.Fatalf("unexpected final translation text: %q", state.Translations[0].Text)
	}
}

func TestApplyNormalizedEventClearsPartialSubtitleWhenFinalSegmentMatches(t *testing.T) {
	state := NewTranslationState()

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      "subtitle",
		Phase:     "partial",
		Text:      "说瑞尔",
		SegmentID: "seg-2",
	})

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      "subtitle",
		Phase:     "final",
		Text:      "说瑞尔。",
		SegmentID: "seg-2",
	})

	if state.PartialSubtitle != "" {
		t.Fatalf("expected partial subtitle to be cleared, got %q", state.PartialSubtitle)
	}
	if state.PartialSubtitleSegmentID != "" {
		t.Fatalf("expected partial subtitle segment id to be cleared, got %q", state.PartialSubtitleSegmentID)
	}
	if len(state.FinalSubtitles) != 1 {
		t.Fatalf("expected one final subtitle, got %d", len(state.FinalSubtitles))
	}
	if state.FinalSubtitles[0].Text != "说瑞尔。" {
		t.Fatalf("unexpected final subtitle text: %q", state.FinalSubtitles[0].Text)
	}
}
