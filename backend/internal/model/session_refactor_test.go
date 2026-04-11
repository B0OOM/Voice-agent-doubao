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
