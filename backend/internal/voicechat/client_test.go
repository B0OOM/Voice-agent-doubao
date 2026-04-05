package voicechat

import (
	"strings"
	"testing"

	"voice-agent-backend/internal/config"
)

func TestBuildStartVoiceChatRequest(t *testing.T) {
	cfg := &config.AppConfig{
		RTCAppID:         "rtc-app-id",
		RoomID:           "room-id",
		UserID:           "user-id",
		AIUserID:         "ai-id",
		SourceLanguage:   "ja",
		TargetLanguage:   "es-mx",
		ASRMode:          "bigmodel",
		ASRAppID:         "asr-app-id",
		ASRAccessToken:   "asr-access-token",
		ASRSilenceTimeMS: 700,
		TTSAppID:         "tts-app-id",
		TTSAccessToken:   "tts-access-token",
		TTSCluster:       "volcano_tts",
		TTSVoiceType:     "BV001_streaming",
		LLMEndpointID:    "endpoint-id",
		LLMHistoryLength: 3,
	}

	request, err := BuildStartVoiceChatRequest(cfg, "task-id")
	if err != nil {
		t.Fatalf("expected request build success, got %v", err)
	}

	if request.AgentConfig.UserID != "ai-id" {
		t.Fatalf("unexpected agent user id: %s", request.AgentConfig.UserID)
	}
	if len(request.AgentConfig.TargetUserID) != 1 || request.AgentConfig.TargetUserID[0] != "user-id" {
		t.Fatalf("unexpected target users: %+v", request.AgentConfig.TargetUserID)
	}
	if request.Config.LLMConfig.EndPointID != "endpoint-id" {
		t.Fatalf("unexpected llm endpoint id: %s", request.Config.LLMConfig.EndPointID)
	}
	if request.Config.ASRConfig.VADConfig.SilenceTime != 700 {
		t.Fatalf("unexpected silence time: %d", request.Config.ASRConfig.VADConfig.SilenceTime)
	}
	if request.Config.ASRConfig.VADConfig.AIVAD {
		t.Fatal("expected ai vad to be disabled by default")
	}
	if request.Config.ASRConfig.ProviderParams.Cluster != "volcengine_streaming_ja" {
		t.Fatalf("unexpected asr cluster: %s", request.Config.ASRConfig.ProviderParams.Cluster)
	}
	if request.Config.ASRConfig.ProviderParams.AccessToken != "asr-access-token" {
		t.Fatalf("unexpected asr access token")
	}
	if request.Config.TTSConfig.ProviderParams.App.Token != "tts-access-token" {
		t.Fatalf("unexpected tts access token")
	}
	if request.Config.TTSConfig.ProviderParams.Audio.VoiceType != "multi_female_maomao_conversation_wvae_bigtts" {
		t.Fatalf("unexpected tts voice type: %s", request.Config.TTSConfig.ProviderParams.Audio.VoiceType)
	}
	if request.AgentConfig.WelcomeMessage == "" {
		t.Fatal("expected welcome message")
	}
	if got := request.Config.LLMConfig.SystemMessages[0]; got == "" {
		t.Fatal("expected translator system prompt")
	} else if want := "Japanese"; !contains(got, want) {
		t.Fatalf("expected system prompt to mention %s, got %q", want, got)
	} else if want := "Spanish"; !contains(got, want) {
		t.Fatalf("expected system prompt to mention %s, got %q", want, got)
	}
}

func contains(input string, substring string) bool {
	return strings.Contains(input, substring)
}
