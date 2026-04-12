package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"voice-agent-backend/internal/model"
	"voice-agent-backend/internal/translation"
)

type AppConfig struct {
	Port              string `json:"port"`
	RTCRuntime        string `json:"rtcRuntime"`
	RTCAppID          string `json:"rtcAppId"`
	RTCAppKey         string `json:"rtcAppKey"`
	OpenAPIAccessKey  string `json:"openAPIAccessKey"`
	OpenAPISecretKey  string `json:"openAPISecretKey"`
	OpenAPIRegion     string `json:"openAPIRegion"`
	VoiceChatVersion  string `json:"voiceChatVersion"`
	RoomID            string `json:"roomId"`
	UserID            string `json:"userId"`
	AIUserID          string `json:"aiUserId"`
	TokenTTLSeconds   int64  `json:"tokenTTLSeconds"`
	VoiceChatEndpoint string `json:"voiceChatEndpoint"`
	SourceLanguage    string `json:"sourceLanguage"`
	TargetLanguage    string `json:"targetLanguage"`
	ASRMode           string `json:"asrMode"`
	ASRAppID          string `json:"asrAppId"`
	ASRAccessToken    string `json:"asrAccessToken"`
	ASRAPIKey         string `json:"asrApiKey"`
	ASRCluster        string `json:"asrCluster"`
	ASRFileEndpoint   string `json:"asrFileEndpoint"`
	ASRSilenceTimeMS  int    `json:"asrSilenceTimeMs"`
	ASRAIVAD          bool   `json:"asrAIVAD"`
	TTSAppID          string `json:"ttsAppId"`
	TTSAccessToken    string `json:"ttsAccessToken"`
	TTSCluster        string `json:"ttsCluster"`
	TTSVoiceType      string `json:"ttsVoiceType"`
	LLMEndpointID     string `json:"llmEndpointId"`
	LLMHistoryLength  int    `json:"llmHistoryLength"`
}

type appConfigFile struct {
	AppConfig
	NewAPIKey string `json:"newApiKey"`
}

// Load 按默认候选路径加载配置文件。
func Load() (*AppConfig, error) {
	return loadPaths([]string{
		"config.local.json",
		filepath.Join("..", "config.local.json"),
		"config.example.json",
		filepath.Join("..", "config.example.json"),
	})
}

// LoadFromPath 从指定路径加载配置文件。
func LoadFromPath(path string) (*AppConfig, error) {
	return loadPaths([]string{path})
}

// loadPaths 依次尝试多个候选路径，并在读取成功后补齐默认值。
func loadPaths(paths []string) (*AppConfig, error) {
	var lastErr error
	for _, path := range paths {
		cfg, err := loadFile(path)
		if err == nil {
			if err := cfg.applyDefaults(); err != nil {
				return nil, err
			}
			return cfg, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			lastErr = err
		}
	}

	if lastErr != nil {
		return nil, lastErr
	}

	return nil, fmt.Errorf("config file not found, checked: %s", strings.Join(paths, ", "))
}

// loadFile 读取并反序列化单个配置文件，同时兼容历史字段名。
func loadFile(path string) (*AppConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var fileCfg appConfigFile
	if err := json.Unmarshal(raw, &fileCfg); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}

	cfg := fileCfg.AppConfig
	if strings.TrimSpace(cfg.ASRAPIKey) == "" {
		cfg.ASRAPIKey = strings.TrimSpace(fileCfg.NewAPIKey)
	}

	return &cfg, nil
}

// applyDefaults 为缺失配置补默认值，并刷新语言派生字段。
func (c *AppConfig) applyDefaults() error {
	if c.Port == "" {
		c.Port = "8090"
	}
	if strings.TrimSpace(c.RTCRuntime) == "" {
		c.RTCRuntime = "auto"
	}
	if c.OpenAPIRegion == "" {
		c.OpenAPIRegion = "cn-north-1"
	}
	if c.VoiceChatVersion == "" {
		c.VoiceChatVersion = "2024-12-01"
	}
	if c.VoiceChatEndpoint == "" {
		c.VoiceChatEndpoint = "https://rtc.volcengineapi.com"
	}
	if c.TokenTTLSeconds == 0 {
		c.TokenTTLSeconds = 7200
	}
	if c.ASRMode == "" {
		c.ASRMode = "bigmodel"
	}
	if strings.TrimSpace(c.SourceLanguage) == "" {
		c.SourceLanguage = translation.DefaultSourceLanguage
	}
	if strings.TrimSpace(c.TargetLanguage) == "" {
		c.TargetLanguage = translation.DefaultTargetLanguage
	}
	if c.TTSCluster == "" {
		c.TTSCluster = "volcano_tts"
	}
	if c.TTSVoiceType == "" {
		c.TTSVoiceType = "BV001_streaming"
	}
	if c.LLMHistoryLength == 0 {
		c.LLMHistoryLength = 3
	}
	if c.ASRSilenceTimeMS == 0 {
		c.ASRSilenceTimeMS = 800
	}

	return c.NormalizeTranslationConfig()
}

// PublicConfig 生成可安全暴露给前端的公开配置。
func (c *AppConfig) PublicConfig() model.ClientConfig {
	return model.ClientConfig{
		RoomID:         c.RoomID,
		UserID:         c.UserID,
		AIUserID:       c.AIUserID,
		SourceLanguage: c.SourceLanguage,
		TargetLanguage: c.TargetLanguage,
	}
}

// PortOrDefault 返回当前端口；为空时使用默认端口。
func (c *AppConfig) PortOrDefault() string {
	if c.Port == "" {
		return "8090"
	}
	return c.Port
}

// Clone 复制一份配置，避免运行时覆盖污染原对象。
func (c *AppConfig) Clone() *AppConfig {
	copy := *c
	return &copy
}

// ApplyOverrides 应用命令行或请求里的运行时覆盖项。
func (c *AppConfig) ApplyOverrides(port string, silenceTimeMS int, aiVAD *bool, sourceLang string, targetLang string) error {
	if strings.TrimSpace(port) != "" {
		c.Port = strings.TrimSpace(port)
	}
	if silenceTimeMS > 0 {
		c.ASRSilenceTimeMS = silenceTimeMS
	}
	if aiVAD != nil {
		c.ASRAIVAD = *aiVAD
	}
	if strings.TrimSpace(sourceLang) != "" {
		c.SourceLanguage = strings.TrimSpace(sourceLang)
	}
	if strings.TrimSpace(targetLang) != "" {
		c.TargetLanguage = strings.TrimSpace(targetLang)
	}

	return c.NormalizeTranslationConfig()
}

// ApplyRTCRuntimeOverride 单独覆盖 helper 运行平台。
func (c *AppConfig) ApplyRTCRuntimeOverride(runtime string) {
	runtime = strings.ToLower(strings.TrimSpace(runtime))
	if runtime == "" {
		return
	}
	c.RTCRuntime = runtime
}

// TranslationPair 基于当前配置解析出规范化后的语言方向。
func (c *AppConfig) TranslationPair() (translation.Pair, error) {
	return c.ResolveTranslationPair("", "")
}

// NormalizeTranslationConfig 统一完成语言别名归一化、合法性校验和派生字段回写。
func (c *AppConfig) NormalizeTranslationConfig() error {
	pair, err := c.TranslationPair()
	if err != nil {
		return err
	}

	c.applyTranslationPair(pair)
	return nil
}

// ResolveTranslationPair 结合入参与当前配置，解析出真实生效的语言方向。
func (c *AppConfig) ResolveTranslationPair(sourceLang string, targetLang string) (translation.Pair, error) {
	sourceLang, targetLang = c.effectiveLanguagePair(sourceLang, targetLang)

	return translation.ResolvePair(sourceLang, targetLang)
}

// effectiveLanguagePair 按“入参 -> 当前配置 -> 默认值”的顺序选择语言方向。
func (c *AppConfig) effectiveLanguagePair(sourceLang string, targetLang string) (string, string) {
	sourceLang = strings.TrimSpace(sourceLang)
	if sourceLang == "" {
		sourceLang = strings.TrimSpace(c.SourceLanguage)
	}
	if sourceLang == "" {
		sourceLang = translation.DefaultSourceLanguage
	}

	targetLang = strings.TrimSpace(targetLang)
	if targetLang == "" {
		targetLang = strings.TrimSpace(c.TargetLanguage)
	}
	if targetLang == "" {
		targetLang = translation.DefaultTargetLanguage
	}

	return sourceLang, targetLang
}

// applyTranslationPair 把解析完成的语言对回写到配置及派生字段中。
func (c *AppConfig) applyTranslationPair(pair translation.Pair) {
	c.SourceLanguage = pair.Source.Code
	c.TargetLanguage = pair.Target.Code
	c.ASRCluster = pair.Source.ASRCluster
	c.TTSVoiceType = pair.Target.TTSVoice
}
