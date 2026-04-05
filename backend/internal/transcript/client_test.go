package transcript

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"voice-agent-backend/internal/config"
)

func TestRecognizeFileUsesLegacyASRHeaders(t *testing.T) {
	tempDir := t.TempDir()
	audioPath := filepath.Join(tempDir, "sample.wav")
	if err := os.WriteFile(audioPath, []byte("fake-audio"), 0o644); err != nil {
		t.Fatalf("write audio fixture failed: %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Api-App-Key"); got != "asr-app-id" {
			t.Fatalf("unexpected app key header: %q", got)
		}
		if got := r.Header.Get("X-Api-Access-Key"); got != "asr-access-token" {
			t.Fatalf("unexpected access token header: %q", got)
		}
		if got := r.Header.Get("X-Api-Resource-Id"); got != DefaultResourceID {
			t.Fatalf("unexpected resource id header: %q", got)
		}
		if got := r.Header.Get("X-Api-Sequence"); got != "-1" {
			t.Fatalf("unexpected sequence header: %q", got)
		}
		if got := r.Header.Get("X-Api-Request-Id"); got == "" {
			t.Fatal("expected request id header")
		}
		if got := r.Header.Get("X-Api-Key"); got != "" {
			t.Fatalf("did not expect X-Api-Key header, got %q", got)
		}

		var request RecognizeRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatalf("decode request failed: %v", err)
		}
		if request.Request.ModelName != "bigmodel" {
			t.Fatalf("unexpected model name: %s", request.Request.ModelName)
		}
		if request.Audio.Data == "" {
			t.Fatal("expected base64 audio data")
		}

		w.Header().Set("X-Api-Status-Code", "20000000")
		w.Header().Set("X-Api-Message", "OK")
		_, _ = w.Write([]byte(`{"audio_info":{"duration":2499},"result":{"text":"关闭透传。","utterances":[{"start_time":450,"end_time":1530,"text":"关闭透传。"}]}}`))
	}))
	defer server.Close()

	cfg := &config.AppConfig{
		ASRAppID:        "asr-app-id",
		ASRAccessToken:  "asr-access-token",
		ASRFileEndpoint: server.URL,
	}

	client := NewClient(cfg)
	response, err := client.RecognizeFile(context.Background(), cfg, audioPath)
	if err != nil {
		t.Fatalf("recognize file failed: %v", err)
	}

	if response.Result.Text != "关闭透传。" {
		t.Fatalf("unexpected transcript text: %q", response.Result.Text)
	}
}

func TestRecognizeFileUsesASRAPIKeyWhenPresent(t *testing.T) {
	tempDir := t.TempDir()
	audioPath := filepath.Join(tempDir, "sample.wav")
	if err := os.WriteFile(audioPath, []byte("fake-audio"), 0o644); err != nil {
		t.Fatalf("write audio fixture failed: %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Api-Key"); got != "new-api-key" {
			t.Fatalf("unexpected api key header: %q", got)
		}
		if got := r.Header.Get("X-Api-Resource-Id"); got != DefaultResourceID {
			t.Fatalf("unexpected resource id header: %q", got)
		}
		if got := r.Header.Get("X-Api-App-Key"); got != "" {
			t.Fatalf("did not expect legacy app key header, got %q", got)
		}

		w.Header().Set("X-Api-Status-Code", "20000000")
		w.Header().Set("X-Api-Message", "OK")
		_, _ = w.Write([]byte(`{"audio_info":{"duration":1234},"result":{"text":"hello world"}}`))
	}))
	defer server.Close()

	cfg := &config.AppConfig{
		ASRAPIKey:       "new-api-key",
		ASRFileEndpoint: server.URL,
	}

	client := NewClient(cfg)
	response, err := client.RecognizeFile(context.Background(), cfg, audioPath)
	if err != nil {
		t.Fatalf("recognize file failed: %v", err)
	}

	if response.Result.Text != "hello world" {
		t.Fatalf("unexpected transcript text: %q", response.Result.Text)
	}
}

func TestWriteOutputWritesTextAndJSON(t *testing.T) {
	tempDir := t.TempDir()
	response := &RecognizeResponse{}
	response.Result.Text = "第一句。\n第二句。"

	textPath := filepath.Join(tempDir, "result.txt")
	if err := WriteOutput(textPath, response); err != nil {
		t.Fatalf("write text output failed: %v", err)
	}

	textBytes, err := os.ReadFile(textPath)
	if err != nil {
		t.Fatalf("read text output failed: %v", err)
	}
	if got := strings.TrimSpace(string(textBytes)); got != "第一句。\n第二句。" {
		t.Fatalf("unexpected text output: %q", got)
	}

	jsonPath := filepath.Join(tempDir, "result.json")
	if err := WriteOutput(jsonPath, response); err != nil {
		t.Fatalf("write json output failed: %v", err)
	}

	jsonBytes, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("read json output failed: %v", err)
	}
	if !strings.Contains(string(jsonBytes), `"text": "第一句。\n第二句。"`) {
		t.Fatalf("unexpected json output: %s", string(jsonBytes))
	}
}
