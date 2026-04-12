package app

import "voice-agent-backend/internal/config"

// RunServer 用最小入口启动完整后端服务。
func RunServer(cfg *config.AppConfig) error {
	runtime, err := NewRuntime(cfg)
	if err != nil {
		return err
	}
	return runtime.Server.ListenAndServe()
}
