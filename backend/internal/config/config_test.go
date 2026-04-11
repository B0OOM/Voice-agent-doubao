package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPublicConfigDoesNotExposeSecrets(t *testing.T) {
	cfg := &AppConfig{
		RTCAppKey:        "rtc-app-key",
		OpenAPIAccessKey: "ak",
		OpenAPISecretKey: "sk",
		RoomID:           "room-1",
		UserID:           "user-1",
		AIUserID:         "ai-1",
	}

	public := cfg.PublicConfig()

	if public.RoomID != "room-1" || public.UserID != "user-1" || public.AIUserID != "ai-1" {
		t.Fatalf("unexpected public config payload: %+v", public)
	}
}

func TestLoadFileAcceptsLegacyNewAPIKeyField(t *testing.T) {
	tempDir := t.TempDir()
	configPath := filepath.Join(tempDir, "config.json")

	if err := os.WriteFile(configPath, []byte(`{
  "port": "8090",
  "sourceLanguage": "en",
  "targetLanguage": "zh",
  "newApiKey": "demo-api-key"
}`), 0o644); err != nil {
		t.Fatalf("write config fixture: %v", err)
	}

	cfg, err := loadFile(configPath)
	if err != nil {
		t.Fatalf("loadFile returned error: %v", err)
	}

	if cfg.ASRAPIKey != "demo-api-key" {
		t.Fatalf("expected legacy newApiKey to populate ASRAPIKey, got %q", cfg.ASRAPIKey)
	}
}

func TestApplyDefaultsSetsRTCRuntimeAuto(t *testing.T) {
	cfg := &AppConfig{
		SourceLanguage: "en",
		TargetLanguage: "zh",
	}

	if err := cfg.applyDefaults(); err != nil {
		t.Fatalf("applyDefaults returned error: %v", err)
	}

	if cfg.RTCRuntime != "auto" {
		t.Fatalf("expected rtc runtime default auto, got %q", cfg.RTCRuntime)
	}
}

func TestApplyRTCRuntimeOverride(t *testing.T) {
	cfg := &AppConfig{RTCRuntime: "auto"}
	cfg.ApplyRTCRuntimeOverride(" WINDOWS ")

	if cfg.RTCRuntime != "windows" {
		t.Fatalf("expected normalized rtc runtime, got %q", cfg.RTCRuntime)
	}
}

func TestApplyOverridesRefreshesDerivedTranslationFields(t *testing.T) {
	cfg := &AppConfig{
		SourceLanguage: "en",
		TargetLanguage: "zh",
	}

	if err := cfg.ApplyOverrides("", 0, nil, "ja-jp", "es-mx"); err != nil {
		t.Fatalf("ApplyOverrides returned error: %v", err)
	}

	if cfg.SourceLanguage != "ja" {
		t.Fatalf("expected normalized source language ja, got %q", cfg.SourceLanguage)
	}
	if cfg.TargetLanguage != "es" {
		t.Fatalf("expected normalized target language es, got %q", cfg.TargetLanguage)
	}
	if cfg.ASRCluster != "volcengine_streaming_ja" {
		t.Fatalf("expected derived ASR cluster for ja, got %q", cfg.ASRCluster)
	}
	if cfg.TTSVoiceType != "multi_female_maomao_conversation_wvae_bigtts" {
		t.Fatalf("expected derived TTS voice for es, got %q", cfg.TTSVoiceType)
	}
}
