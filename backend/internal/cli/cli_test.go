package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"voice-agent-backend/internal/model"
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

func TestNewRuntimeFlagSetUsesExpectedDefaults(t *testing.T) {
	flags, runtimeFlags := newRuntimeFlagSet("serve", defaultSourceLang, defaultTargetLang)
	if err := flags.Parse(nil); err != nil {
		t.Fatalf("parse flags: %v", err)
	}

	if *runtimeFlags.sourceLang != defaultSourceLang {
		t.Fatalf("unexpected default source language: %q", *runtimeFlags.sourceLang)
	}
	if *runtimeFlags.targetLang != defaultTargetLang {
		t.Fatalf("unexpected default target language: %q", *runtimeFlags.targetLang)
	}
}

func TestTerminalRendererDoesNotRepeatUnchangedPartialAfterLogUpdate(t *testing.T) {
	renderer := newTerminalRenderer()
	renderer.targetLanguage = "en"

	output := captureStdout(t, func() {
		state := &model.TranslationState{
			Logs: []model.LogEntry{
				{ID: "log-1", Level: "error", Message: "boom"},
			},
			PartialTranslation: "same partial",
		}

		renderer.renderState(state)
		renderer.renderState(state)
	})

	if count := strings.Count(output, "英文译文> same partial"); count != 1 {
		t.Fatalf("expected unchanged partial to be printed once, got %d output=%q", count, output)
	}
}

func TestTerminalRendererPrintsUpdatedFinalTranslationForSameSegment(t *testing.T) {
	renderer := newTerminalRenderer()
	renderer.targetLanguage = "en"

	output := captureStdout(t, func() {
		renderer.renderState(&model.TranslationState{
			Translations: []model.TranscriptLine{
				{SegmentID: "seg-1", Text: "streaming respo"},
			},
		})
		renderer.renderState(&model.TranslationState{
			Translations: []model.TranscriptLine{
				{SegmentID: "seg-1", Text: "streaming response"},
			},
		})
	})

	if !strings.Contains(output, "英文译文# streaming respo") {
		t.Fatalf("expected first final translation to be printed, output=%q", output)
	}
	if !strings.Contains(output, "英文译文# streaming response") {
		t.Fatalf("expected corrected final translation to be printed, output=%q", output)
	}
}

func TestTerminalRendererClipsLongLiveLineWithinWidthLimit(t *testing.T) {
	renderer := newTerminalRenderer()
	renderer.sourceLanguage = "zh"
	renderer.targetLanguage = "en"
	renderer.liveLineMaxWidth = 32

	line := renderer.liveLineText(&model.TranslationState{
		PartialSubtitle:             "这是一个很长很长的中文实时字幕片段，用来验证终端裁剪逻辑。",
		PartialSubtitleSegmentID:    "seg-1",
		PartialTranslation:          "This is a very long streaming translation used to test terminal clipping.",
		PartialTranslationSegmentID: "seg-1",
	})

	if width := displayWidth(line); width > renderer.liveLineMaxWidth {
		t.Fatalf("expected clipped live line width <= %d, got %d line=%q", renderer.liveLineMaxWidth, width, line)
	}
	if !strings.Contains(line, "...") {
		t.Fatalf("expected clipped live line to contain ellipsis, line=%q", line)
	}
}

func TestTerminalRendererSkipsMismatchedPartialTranslation(t *testing.T) {
	renderer := newTerminalRenderer()
	renderer.sourceLanguage = "zh"
	renderer.targetLanguage = "ja"
	renderer.liveLineMaxWidth = 80

	line := renderer.liveLineText(&model.TranslationState{
		PartialSubtitle:             "新的中文原文",
		PartialSubtitleSegmentID:    "seg-new",
		PartialTranslation:          "古い翻訳",
		PartialTranslationSegmentID: "seg-old",
	})

	if !strings.Contains(line, "中文原文> 新的中文原文") {
		t.Fatalf("expected subtitle partial to remain visible, line=%q", line)
	}
	if strings.Contains(line, "古い翻訳") {
		t.Fatalf("expected stale translation partial to be hidden, line=%q", line)
	}
}

func TestTerminalRendererHidesSubtitlePartialAfterFinalPrinted(t *testing.T) {
	renderer := newTerminalRenderer()
	renderer.sourceLanguage = "zh"
	renderer.targetLanguage = "en"

	line := renderer.liveLineText(&model.TranslationState{
		PartialSubtitle:          "same subtitle partial",
		PartialSubtitleSegmentID: "seg-1",
		FinalSubtitles: []model.TranscriptLine{
			{SegmentID: "seg-1", Text: "same subtitle final"},
		},
	})

	if line != "" {
		t.Fatalf("expected subtitle partial to be hidden after final exists, line=%q", line)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()

	originalStdout := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("create stdout pipe: %v", err)
	}

	os.Stdout = writer
	defer func() {
		os.Stdout = originalStdout
	}()

	fn()

	_ = writer.Close()
	output, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil {
		t.Fatalf("read captured stdout: %v", err)
	}
	return string(output)
}
