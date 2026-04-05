package cli

import (
	"os"
	"path/filepath"
	"testing"

	"voice-agent-backend/internal/transcript"
)

func TestParseOptionalBool(t *testing.T) {
	value, err := parseOptionalBool("true")
	if err != nil {
		t.Fatalf("expected bool parse success, got %v", err)
	}
	if value == nil || !*value {
		t.Fatalf("expected true value, got %+v", value)
	}

	value, err = parseOptionalBool("")
	if err != nil {
		t.Fatalf("expected empty string to be allowed, got %v", err)
	}
	if value != nil {
		t.Fatalf("expected nil for empty string, got %+v", value)
	}
}

func TestTranscriptDefaultOutputPath(t *testing.T) {
	got := transcript.DefaultOutputPath(`C:\tmp\sample.wav`)
	want := `C:\tmp\sample.txt`
	if got != want {
		t.Fatalf("unexpected transcript output path: got %q want %q", got, want)
	}
}

func TestResolveUserPathUsesCallerWorkingDirectory(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("MINI_TMK_AGENT_CALLER_CWD", tempDir)

	got, err := resolveUserPath(`.\demo.mp3`)
	if err != nil {
		t.Fatalf("resolveUserPath returned error: %v", err)
	}

	want := filepath.Clean(filepath.Join(tempDir, `.\demo.mp3`))
	if got != want {
		t.Fatalf("unexpected resolved path: got %q want %q", got, want)
	}
}

func TestResolveUserPathFallsBackToCurrentDirectory(t *testing.T) {
	t.Setenv("MINI_TMK_AGENT_CALLER_CWD", "")

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd failed: %v", err)
	}

	got, err := resolveUserPath("demo.txt")
	if err != nil {
		t.Fatalf("resolveUserPath returned error: %v", err)
	}

	want := filepath.Clean(filepath.Join(cwd, "demo.txt"))
	if got != want {
		t.Fatalf("unexpected resolved path: got %q want %q", got, want)
	}
}

func TestShouldPrintTerminalLog(t *testing.T) {
	if shouldPrintTerminalLog("info") {
		t.Fatal("expected info logs to be hidden in terminal output")
	}
	if !shouldPrintTerminalLog("error") {
		t.Fatal("expected error logs to be shown in terminal output")
	}
	if !shouldPrintTerminalLog("success") {
		t.Fatal("expected success logs to be shown in terminal output")
	}
}
