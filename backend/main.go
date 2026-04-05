package main

import (
	"log"

	"voice-agent-backend/internal/app"
	"voice-agent-backend/internal/config"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	if err := app.RunServer(cfg); err != nil {
		log.Fatalf("run server: %v", err)
	}
}
