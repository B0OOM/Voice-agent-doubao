package model

import "testing"

func TestApplyNormalizedEventCompensatesFinalTranslationFromPartial(t *testing.T) {
	state := NewTranslationState()

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      EventKindTranslation,
		Phase:     EventPhasePartial,
		Text:      "partial translation",
		SegmentID: "seg-3",
	})

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      EventKindSubtitle,
		Phase:     EventPhaseFinal,
		Text:      "final subtitle",
		SegmentID: "seg-3",
		Seq:       3,
		Timestamp: 123,
	})

	if state.PartialTranslation != "" {
		t.Fatalf("expected partial translation to be cleared, got %q", state.PartialTranslation)
	}
	if state.PartialTranslationSegmentID != "" {
		t.Fatalf("expected partial translation segment id to be cleared, got %q", state.PartialTranslationSegmentID)
	}
	if len(state.Translations) != 1 {
		t.Fatalf("expected one compensated translation, got %d", len(state.Translations))
	}
	if state.Translations[0].Text != "partial translation" {
		t.Fatalf("unexpected compensated translation text: %q", state.Translations[0].Text)
	}
}

func TestApplyNormalizedEventKeepsMoreCompletePartialWhenFinalIsShorter(t *testing.T) {
	state := NewTranslationState()

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      EventKindTranslation,
		Phase:     EventPhasePartial,
		Text:      "streaming response",
		SegmentID: "seg-1",
	})

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      EventKindTranslation,
		Phase:     EventPhaseFinal,
		Text:      "streaming respo",
		SegmentID: "seg-1",
	})

	if len(state.Translations) != 1 {
		t.Fatalf("expected one final translation, got %d", len(state.Translations))
	}
	if state.Translations[0].Text != "streaming response" {
		t.Fatalf("expected more complete text to be kept, got %q", state.Translations[0].Text)
	}
}

func TestApplyNormalizedEventUpdatesExistingFinalWhenLaterFinalIsLonger(t *testing.T) {
	state := NewTranslationState()

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      EventKindTranslation,
		Phase:     EventPhaseFinal,
		Text:      "streaming respo",
		SegmentID: "seg-2",
	})

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      EventKindTranslation,
		Phase:     EventPhaseFinal,
		Text:      "streaming response",
		SegmentID: "seg-2",
	})

	if len(state.Translations) != 1 {
		t.Fatalf("expected one final translation after update, got %d", len(state.Translations))
	}
	if state.Translations[0].Text != "streaming response" {
		t.Fatalf("expected final translation to be updated, got %q", state.Translations[0].Text)
	}
}

func TestCompensatedTranslationReusesPartialSegmentID(t *testing.T) {
	state := NewTranslationState()

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      EventKindTranslation,
		Phase:     EventPhasePartial,
		Text:      "Hello wor",
		SegmentID: "translation-seg",
	})

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      EventKindSubtitle,
		Phase:     EventPhaseFinal,
		Text:      "你好世界",
		SegmentID: "subtitle-seg",
		Seq:       1,
		Timestamp: 123,
	})

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      EventKindTranslation,
		Phase:     EventPhaseFinal,
		Text:      "Hello world",
		SegmentID: "translation-seg",
	})

	if len(state.Translations) != 1 {
		t.Fatalf("expected one translation line after compensation and final update, got %d", len(state.Translations))
	}
	if state.Translations[0].SegmentID != "translation-seg" {
		t.Fatalf("expected translation segment id to be reused, got %q", state.Translations[0].SegmentID)
	}
	if state.Translations[0].Text != "Hello world" {
		t.Fatalf("expected final translation text to be updated, got %q", state.Translations[0].Text)
	}
}

func TestCompensateFinalTranslationKeepsOlderPendingSegmentWhenNewerPartialArrives(t *testing.T) {
	state := NewTranslationState()

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      EventKindTranslation,
		Phase:     EventPhasePartial,
		Text:      "the first long translation response",
		SegmentID: "seg-1",
	})
	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      EventKindTranslation,
		Phase:     EventPhasePartial,
		Text:      "the second segment",
		SegmentID: "seg-2",
	})

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      EventKindSubtitle,
		Phase:     EventPhaseFinal,
		Text:      "第一段",
		SegmentID: "seg-1",
		Seq:       1,
	})

	if len(state.Translations) != 1 {
		t.Fatalf("expected compensated translation for first segment, got %d", len(state.Translations))
	}
	if state.Translations[0].Text != "the first long translation response" {
		t.Fatalf("unexpected compensated translation text: %q", state.Translations[0].Text)
	}
	if state.PartialTranslation != "the second segment" {
		t.Fatalf("expected newer segment to remain current partial, got %q", state.PartialTranslation)
	}
}

func TestApplyNormalizedEventKeepsOlderPendingSubtitleWhenNewerPartialArrives(t *testing.T) {
	state := NewTranslationState()

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      EventKindSubtitle,
		Phase:     EventPhasePartial,
		Text:      "第一段还没说完的更完整版本",
		SegmentID: "seg-1",
	})
	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      EventKindSubtitle,
		Phase:     EventPhasePartial,
		Text:      "第二段",
		SegmentID: "seg-2",
	})

	ApplyNormalizedEvent(&state, NormalizedEvent{
		Kind:      EventKindSubtitle,
		Phase:     EventPhaseFinal,
		Text:      "第一段还没说完",
		SegmentID: "seg-1",
		Seq:       1,
	})

	if len(state.FinalSubtitles) != 1 {
		t.Fatalf("expected one final subtitle, got %d", len(state.FinalSubtitles))
	}
	if state.FinalSubtitles[0].Text != "第一段还没说完的更完整版本" {
		t.Fatalf("expected older pending subtitle to be kept, got %q", state.FinalSubtitles[0].Text)
	}
	if state.PartialSubtitle != "第二段" {
		t.Fatalf("expected newer segment to remain current partial subtitle, got %q", state.PartialSubtitle)
	}
}
