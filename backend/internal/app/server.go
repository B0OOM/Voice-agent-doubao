package app

import "voice-agent-backend/internal/config"

func RunServer(cfg *config.AppConfig) error {
	runtime, err := NewRuntime(cfg)
	if err != nil {
		return err
	}
	return runtime.Server.ListenAndServe()
}
