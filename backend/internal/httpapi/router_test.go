package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"voice-agent-backend/internal/config"
	"voice-agent-backend/internal/model"
	"voice-agent-backend/internal/session"
	"voice-agent-backend/internal/task"
)

type fakeVoiceChatClient struct {
	startCalls int
	stopCalls  int
	lastConfig *config.AppConfig
}

func (f *fakeVoiceChatClient) Start(_ context.Context, cfg *config.AppConfig, _ string) ([]byte, error) {
	f.startCalls++
	f.lastConfig = cfg.Clone()
	return []byte(`{"ok":true}`), nil
}

func (f *fakeVoiceChatClient) Stop(context.Context, *config.AppConfig, string) ([]byte, error) {
	f.stopCalls++
	return []byte(`{"ok":true}`), nil
}

func TestRemovedMirrorRoutesReturnNotFound(t *testing.T) {
	router := NewRouter(&config.AppConfig{}, task.NewManager(), session.NewManager(), nil, nil)

	for _, path := range []string{
		"/api/rtc/token",
		"/api/voice-chat/events",
		"/api/webrtc-log",
	} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		recorder := httptest.NewRecorder()

		router.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusNotFound {
			t.Fatalf("expected %s to be missing, got %d", path, recorder.Code)
		}
	}
}

func TestStartVoiceChatAcceptsSupportedLanguagePair(t *testing.T) {
	client := &fakeVoiceChatClient{}
	cfg := &config.AppConfig{
		RoomID:         "room-1",
		UserID:         "user-1",
		AIUserID:       "ai-1",
		SourceLanguage: "en",
		TargetLanguage: "zh",
	}

	router := NewRouter(cfg, task.NewManager(), session.NewManager(), client, nil)
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/voice-chat/start",
		strings.NewReader(`{"sourceLang":"zh-cn","targetLang":"en"}`),
	)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected start route success, got %d body=%s", recorder.Code, recorder.Body.String())
	}
	if client.startCalls != 1 {
		t.Fatalf("expected start to be called once, got %d", client.startCalls)
	}
	if client.lastConfig == nil {
		t.Fatal("expected runtime config to be captured")
	}
	if client.lastConfig.SourceLanguage != "zh" {
		t.Fatalf("unexpected runtime source language: %s", client.lastConfig.SourceLanguage)
	}
	if client.lastConfig.TargetLanguage != "en" {
		t.Fatalf("unexpected runtime target language: %s", client.lastConfig.TargetLanguage)
	}
	if client.lastConfig.ASRCluster != "volcengine_streaming" {
		t.Fatalf("unexpected runtime asr cluster: %s", client.lastConfig.ASRCluster)
	}
	if client.lastConfig.TTSVoiceType != "en_male_tim_uranus_bigtts" {
		t.Fatalf("unexpected runtime tts voice type: %s", client.lastConfig.TTSVoiceType)
	}

	var response model.StartTaskResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.SourceLanguage != "zh" || response.TargetLanguage != "en" {
		t.Fatalf("unexpected response language pair: %+v", response)
	}
}

func TestStartVoiceChatRejectsSameLanguagePair(t *testing.T) {
	client := &fakeVoiceChatClient{}
	cfg := &config.AppConfig{
		RoomID:         "room-1",
		UserID:         "user-1",
		AIUserID:       "ai-1",
		SourceLanguage: "en",
		TargetLanguage: "zh",
	}

	router := NewRouter(cfg, task.NewManager(), session.NewManager(), client, nil)
	request := httptest.NewRequest(
		http.MethodPost,
		"/api/voice-chat/start",
		strings.NewReader(`{"sourceLang":"en","targetLang":"en-us"}`),
	)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected invalid pair to be rejected, got %d body=%s", recorder.Code, recorder.Body.String())
	}
	if client.startCalls != 0 {
		t.Fatalf("expected start to be skipped, got %d calls", client.startCalls)
	}
}
