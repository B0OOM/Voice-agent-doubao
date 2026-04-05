package nativertc

import "testing"

func TestNormalizeRTCRuntime(t *testing.T) {
	if got := normalizeRTCRuntime(""); got != "auto" {
		t.Fatalf("expected empty runtime to normalize to auto, got %q", got)
	}
	if got := normalizeRTCRuntime(" WINDOWS "); got != "windows" {
		t.Fatalf("expected trimmed runtime to normalize to windows, got %q", got)
	}
}

func TestResolveHelperTargetHonorsExplicitRuntime(t *testing.T) {
	target, err := resolveHelperTarget("linux")
	if err != nil {
		t.Fatalf("resolveHelperTarget returned error: %v", err)
	}
	if target.runtime != "linux" {
		t.Fatalf("expected linux target, got %+v", target)
	}
}

func TestQuoteWindowsArg(t *testing.T) {
	got := quoteWindowsArg(`hello "world"`)
	want := `"hello \"world\""`
	if got != want {
		t.Fatalf("unexpected quoted arg: got %q want %q", got, want)
	}
}
