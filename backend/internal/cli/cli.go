package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"voice-agent-backend/internal/app"
	"voice-agent-backend/internal/config"
	"voice-agent-backend/internal/transcript"
)

const (
	defaultSourceLang = "en"
	defaultTargetLang = "zh"
)

func Run(args []string) error {
	command := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command = args[0]
		args = args[1:]
	}

	switch command {
	case "stream":
		return runStream(args)
	case "transcript":
		return runTranscript(args)
	case "serve":
		return runServe(args)
	case "show-config":
		return runShowConfig(args)
	case "help", "-h", "--help":
		printUsage(os.Stdout)
		return nil
	default:
		printUsage(os.Stderr)
		return fmt.Errorf("unknown command: %s", command)
	}
}

func runStream(args []string) error {
	flags := flag.NewFlagSet("stream", flag.ContinueOnError)
	flags.SetOutput(io.Discard)

	configPath := flags.String("config", "", "Path to config file")
	port := flags.String("port", "", "Override backend port")
	rtcRuntime := flags.String("rtc-runtime", "", "RTC helper runtime: auto, linux, windows")
	silenceMS := flags.Int("silence-ms", 0, "Override ASR silence time in milliseconds")
	aiVAD := flags.String("aivad", "", "Override ASR AIVAD, use true or false")
	sourceLang := flags.String("source-lang", defaultSourceLang, "Source language")
	targetLang := flags.String("target-lang", defaultTargetLang, "Target language")
	ui := flags.String("ui", "terminal", "UI mode: terminal, web, both")
	noOpen := flags.Bool("no-open", false, "Do not open the browser automatically")
	if err := flags.Parse(args); err != nil {
		return err
	}

	cfg, err := loadConfigWithOverrides(*configPath, *port, *rtcRuntime, *silenceMS, *aiVAD, *sourceLang, *targetLang)
	if err != nil {
		return err
	}

	pair, err := cfg.TranslationPair()
	if err != nil {
		return err
	}

	log.Printf(
		"starting stream session on :%s (source=%s, target=%s, ui=%s, aivad=%t, silence=%dms)",
		cfg.PortOrDefault(),
		pair.Source.Code,
		pair.Target.Code,
		*ui,
		cfg.ASRAIVAD,
		cfg.ASRSilenceTimeMS,
	)
	if !isSupportedUI(*ui) {
		return fmt.Errorf("invalid --ui value %q, use terminal, web, or both", *ui)
	}
	return runInteractiveStream(cfg, streamOptions{
		ui:       *ui,
		autoOpen: !*noOpen,
		source:   pair.Source.Code,
		target:   pair.Target.Code,
	})
}

func runServe(args []string) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(io.Discard)

	configPath := flags.String("config", "", "Path to config file")
	port := flags.String("port", "", "Override backend port")
	rtcRuntime := flags.String("rtc-runtime", "", "RTC helper runtime: auto, linux, windows")
	silenceMS := flags.Int("silence-ms", 0, "Override ASR silence time in milliseconds")
	aiVAD := flags.String("aivad", "", "Override ASR AIVAD, use true or false")
	sourceLang := flags.String("source-lang", defaultSourceLang, "Source language")
	targetLang := flags.String("target-lang", defaultTargetLang, "Target language")
	if err := flags.Parse(args); err != nil {
		return err
	}

	cfg, err := loadConfigWithOverrides(*configPath, *port, *rtcRuntime, *silenceMS, *aiVAD, *sourceLang, *targetLang)
	if err != nil {
		return err
	}

	pair, err := cfg.TranslationPair()
	if err != nil {
		return err
	}

	log.Printf(
		"starting backend server on :%s (source=%s, target=%s, aivad=%t, silence=%dms)",
		cfg.PortOrDefault(),
		pair.Source.Code,
		pair.Target.Code,
		cfg.ASRAIVAD,
		cfg.ASRSilenceTimeMS,
	)
	return app.RunServer(cfg)
}

func runTranscript(args []string) error {
	flags := flag.NewFlagSet("transcript", flag.ContinueOnError)
	flags.SetOutput(io.Discard)

	configPath := flags.String("config", "", "Path to config file")
	filePath := flags.String("file", "", "Path to local audio file")
	outputPath := flags.String("output", "", "Destination transcript file path")
	if err := flags.Parse(args); err != nil {
		return err
	}

	audioPath := strings.TrimSpace(*filePath)
	if audioPath == "" {
		return fmt.Errorf("--file is required")
	}
	audioPath, err := resolveUserPath(audioPath)
	if err != nil {
		return fmt.Errorf("resolve input file path failed: %w", err)
	}

	cfg, err := loadConfigWithOverrides(*configPath, "", "", 0, "", "", "")
	if err != nil {
		return err
	}

	client := transcript.NewClient(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	result, err := client.RecognizeFile(ctx, cfg, audioPath)
	if err != nil {
		return err
	}

	destination := strings.TrimSpace(*outputPath)
	if destination == "" {
		destination = transcript.DefaultOutputPath(audioPath)
	} else {
		destination, err = resolveUserPath(destination)
		if err != nil {
			return fmt.Errorf("resolve output path failed: %w", err)
		}
	}

	if err := transcript.WriteOutput(destination, result); err != nil {
		return err
	}

	log.Printf("transcript saved to %s", destination)
	return nil
}

func runShowConfig(args []string) error {
	flags := flag.NewFlagSet("show-config", flag.ContinueOnError)
	flags.SetOutput(io.Discard)

	configPath := flags.String("config", "", "Path to config file")
	port := flags.String("port", "", "Override backend port")
	rtcRuntime := flags.String("rtc-runtime", "", "RTC helper runtime: auto, linux, windows")
	silenceMS := flags.Int("silence-ms", 0, "Override ASR silence time in milliseconds")
	aiVAD := flags.String("aivad", "", "Override ASR AIVAD, use true or false")
	sourceLang := flags.String("source-lang", "", "Override source language")
	targetLang := flags.String("target-lang", "", "Override target language")
	if err := flags.Parse(args); err != nil {
		return err
	}

	cfg, err := loadConfigWithOverrides(*configPath, *port, *rtcRuntime, *silenceMS, *aiVAD, *sourceLang, *targetLang)
	if err != nil {
		return err
	}

	pair, err := cfg.TranslationPair()
	if err != nil {
		return err
	}

	payload := map[string]any{
		"port":              cfg.PortOrDefault(),
		"rtcRuntime":        cfg.RTCRuntime,
		"sourceLanguage":    pair.Source.Code,
		"targetLanguage":    pair.Target.Code,
		"rtcAppId":          cfg.RTCAppID,
		"roomId":            cfg.RoomID,
		"userId":            cfg.UserID,
		"aiUserId":          cfg.AIUserID,
		"voiceChatVersion":  cfg.VoiceChatVersion,
		"voiceChatEndpoint": cfg.VoiceChatEndpoint,
		"asrMode":           cfg.ASRMode,
		"asrCluster":        cfg.ASRCluster,
		"asrSilenceTimeMs":  cfg.ASRSilenceTimeMS,
		"asrAIVAD":          cfg.ASRAIVAD,
		"ttsCluster":        cfg.TTSCluster,
		"ttsVoiceType":      cfg.TTSVoiceType,
		"llmEndpointId":     cfg.LLMEndpointID,
		"llmHistoryLength":  cfg.LLMHistoryLength,
		"hasRTCAppKey":      cfg.RTCAppKey != "",
		"hasOpenAPIAK":      cfg.OpenAPIAccessKey != "",
		"hasOpenAPISK":      cfg.OpenAPISecretKey != "",
		"hasASRToken":       cfg.ASRAccessToken != "",
		"hasASRAPIKey":      cfg.ASRAPIKey != "",
		"hasTTSToken":       cfg.TTSAccessToken != "",
	}

	encoded, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(encoded))
	return nil
}

func loadConfigWithOverrides(path string, port string, rtcRuntime string, silenceMS int, aiVADRaw string, sourceLang string, targetLang string) (*config.AppConfig, error) {
	var (
		cfg *config.AppConfig
		err error
	)

	if strings.TrimSpace(path) == "" {
		cfg, err = config.Load()
	} else {
		cfg, err = config.LoadFromPath(path)
	}
	if err != nil {
		return nil, err
	}

	clone := cfg.Clone()
	clone.ApplyRTCRuntimeOverride(rtcRuntime)
	aiVAD, err := parseOptionalBool(aiVADRaw)
	if err != nil {
		return nil, err
	}
	if err := clone.ApplyOverrides(port, silenceMS, aiVAD, sourceLang, targetLang); err != nil {
		return nil, err
	}
	return clone, nil
}

func parseOptionalBool(raw string) (*bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}

	value, err := strconv.ParseBool(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid --aivad value %q, use true or false", raw)
	}
	return &value, nil
}

func printUsage(output io.Writer) {
	fmt.Fprintln(output, "mini-tmk-agent commands:")
	fmt.Fprintln(output, "  serve        Start the backend server only")
	fmt.Fprintln(output, "  stream       Start an interactive session and launch web/terminal UI")
	fmt.Fprintln(output, "  transcript   Transcribe a local audio file into a local output file")
	fmt.Fprintln(output, "  show-config  Print the effective runtime config without secrets")
	fmt.Fprintln(output, "")
	fmt.Fprintln(output, "Examples:")
	fmt.Fprintln(output, "  go run ./cmd/mini-tmk-agent")
	fmt.Fprintln(output, "  go run ./cmd/mini-tmk-agent serve --source-lang zh --target-lang en")
	fmt.Fprintln(output, "  go run ./cmd/mini-tmk-agent stream --source-lang zh --target-lang en --ui terminal")
	fmt.Fprintln(output, "  go run ./cmd/mini-tmk-agent transcript --file demo.wav --output demo.txt")
	fmt.Fprintln(output, "  go run ./cmd/mini-tmk-agent stream --source-lang ja --target-lang es --ui web")
	fmt.Fprintln(output, "  go run ./cmd/mini-tmk-agent show-config --source-lang ja --target-lang es")
	fmt.Fprintln(output, "")
	fmt.Fprintln(output, "Supported languages:")
	fmt.Fprintln(output, "  zh, en, ja, es")
}

func isSupportedUI(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "terminal", "web", "both":
		return true
	default:
		return false
	}
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func resolveUserPath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", nil
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path), nil
	}

	baseDir := strings.TrimSpace(os.Getenv("MINI_TMK_AGENT_CALLER_CWD"))
	if baseDir == "" {
		var err error
		baseDir, err = os.Getwd()
		if err != nil {
			return "", err
		}
	}

	return filepath.Clean(filepath.Join(baseDir, path)), nil
}
