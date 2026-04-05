package app

import (
	"fmt"
	"log"
	"net/http"

	"voice-agent-backend/internal/config"
	"voice-agent-backend/internal/httpapi"
	"voice-agent-backend/internal/nativertc"
	"voice-agent-backend/internal/session"
	"voice-agent-backend/internal/task"
	"voice-agent-backend/internal/voicechat"
)

type Runtime struct {
	Server    *http.Server
	Sessions  *session.Manager
	NativeRTC *nativertc.Manager
}

func NewRuntime(cfg *config.AppConfig) (*Runtime, error) {
	pair, err := cfg.TranslationPair()
	if err != nil {
		return nil, fmt.Errorf("invalid translation config: %w", err)
	}

	cfg = cfg.Clone()
	cfg.SourceLanguage = pair.Source.Code
	cfg.TargetLanguage = pair.Target.Code
	cfg.ASRCluster = pair.Source.ASRCluster
	cfg.TTSVoiceType = pair.Target.TTSVoice

	taskManager := task.NewManager()
	sessionManager := session.NewManager()
	nativeRTCManager := nativertc.NewManager(sessionManager)
	client := voicechat.NewClient(cfg)
	router := httpapi.NewRouter(cfg, taskManager, sessionManager, client, nativeRTCManager)

	addr := ":" + cfg.PortOrDefault()
	log.Printf("backend listening on %s", addr)

	server := &http.Server{
		Addr:    addr,
		Handler: router,
	}
	server.RegisterOnShutdown(func() {
		_ = nativeRTCManager.StopAll()
	})

	return &Runtime{
		Server:    server,
		Sessions:  sessionManager,
		NativeRTC: nativeRTCManager,
	}, nil
}
