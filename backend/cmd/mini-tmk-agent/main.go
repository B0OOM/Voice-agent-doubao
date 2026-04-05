package main

import (
	"log"
	"os"

	"voice-agent-backend/internal/cli"
)

func main() {
	if err := cli.Run(os.Args[1:]); err != nil {
		log.Fatalf("mini-tmk-agent failed: %v", err)
	}
}
