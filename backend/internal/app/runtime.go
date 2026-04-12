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

// NewRuntime 组装后端运行时依赖，并返回可直接启动的 HTTP 服务。
func NewRuntime(cfg *config.AppConfig) (*Runtime, error) {
	cfg = cfg.Clone()
	if err := cfg.NormalizeTranslationConfig(); err != nil {
		return nil, fmt.Errorf("invalid translation config: %w", err)
	}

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
