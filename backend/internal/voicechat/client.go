package voicechat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/volcengine/volc-sdk-golang/base"

	"voice-agent-backend/internal/config"
	"voice-agent-backend/internal/logging"
	"voice-agent-backend/internal/translation"
)

type Client struct {
	httpClient  *http.Client
	endpoint    string
	version     string
	credentials base.Credentials
}

type APIError struct {
	Action     string `json:"action"`
	StatusCode int    `json:"statusCode"`
	Message    string `json:"message"`
	Body       string `json:"body"`
}

// Error 返回更适合直接打印的 OpenAPI 错误信息。
func (e *APIError) Error() string {
	return fmt.Sprintf("%s failed with status %d: %s", e.Action, e.StatusCode, e.Message)
}

type openAPIEnvelope struct {
	ResponseMetadata struct {
		RequestID string `json:"RequestId"`
		Error     *struct {
			Code    string `json:"Code"`
			Message string `json:"Message"`
		} `json:"Error"`
	} `json:"ResponseMetadata"`
}

type StartVoiceChatRequest struct {
	AppID       string                 `json:"AppId"`
	RoomID      string                 `json:"RoomId"`
	TaskID      string                 `json:"TaskId"`
	AgentConfig StartVoiceChatAgent    `json:"AgentConfig"`
	Config      StartVoiceChatSettings `json:"Config"`
}

type StartVoiceChatAgent struct {
	TargetUserID                    []string `json:"TargetUserId"`
	WelcomeMessage                  string   `json:"WelcomeMessage"`
	UserID                          string   `json:"UserId"`
	EnableConversationStateCallback bool     `json:"EnableConversationStateCallback"`
}

type StartVoiceChatSettings struct {
	ASRConfig     ASRConfig `json:"ASRConfig"`
	TTSConfig     TTSConfig `json:"TTSConfig"`
	LLMConfig     LLMConfig `json:"LLMConfig"`
	InterruptMode int       `json:"InterruptMode"`
}

type ASRConfig struct {
	Provider       string            `json:"Provider"`
	VADConfig      VADConfig         `json:"VADConfig"`
	ProviderParams ASRProviderParams `json:"ProviderParams"`
}

type VADConfig struct {
	SilenceTime int  `json:"SilenceTime"`
	AIVAD       bool `json:"AIVAD"`
}

type ASRProviderParams struct {
	Mode        string `json:"Mode"`
	AppID       string `json:"AppId"`
	AccessToken string `json:"AccessToken"`
	Cluster     string `json:"Cluster"`
}

type TTSConfig struct {
	Provider       string            `json:"Provider"`
	ProviderParams TTSProviderParams `json:"ProviderParams"`
}

type TTSProviderParams struct {
	App   TTSAppConfig   `json:"app"`
	Audio TTSAudioConfig `json:"audio"`
}

type TTSAppConfig struct {
	AppID   string `json:"appid"`
	Token   string `json:"token"`
	Cluster string `json:"cluster"`
}

type TTSAudioConfig struct {
	VoiceType   string  `json:"voice_type"`
	SpeedRatio  float64 `json:"speed_ratio"`
	PitchRatio  float64 `json:"pitch_ratio"`
	VolumeRatio float64 `json:"volume_ratio"`
}

type LLMConfig struct {
	Mode           string   `json:"Mode"`
	EndPointID     string   `json:"EndPointId"`
	SystemMessages []string `json:"SystemMessages"`
	HistoryLength  int      `json:"HistoryLength"`
}

type StopVoiceChatRequest struct {
	AppID  string `json:"AppId"`
	RoomID string `json:"RoomId"`
	TaskID string `json:"TaskId"`
}

// NewClient 根据全局配置创建火山 OpenAPI 客户端。
func NewClient(cfg *config.AppConfig) *Client {
	return &Client{
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		endpoint: strings.TrimRight(cfg.VoiceChatEndpoint, "/"),
		version:  cfg.VoiceChatVersion,
		credentials: base.Credentials{
			AccessKeyID:     cfg.OpenAPIAccessKey,
			SecretAccessKey: cfg.OpenAPISecretKey,
			Service:         "rtc",
			Region:          cfg.OpenAPIRegion,
		},
	}
}

// Start 调用 StartVoiceChat，启动一场实时翻译任务。
func (c *Client) Start(ctx context.Context, cfg *config.AppConfig, taskID string) ([]byte, error) {
	req, err := BuildStartVoiceChatRequest(cfg, taskID)
	if err != nil {
		return nil, err
	}
	return c.call(ctx, "StartVoiceChat", req)
}

// Stop 调用 StopVoiceChat，停止指定任务。
func (c *Client) Stop(ctx context.Context, cfg *config.AppConfig, taskID string) ([]byte, error) {
	req := StopVoiceChatRequest{
		AppID:  cfg.RTCAppID,
		RoomID: cfg.RoomID,
		TaskID: taskID,
	}
	return c.call(ctx, "StopVoiceChat", req)
}

// BuildStartVoiceChatRequest 组装启动实时翻译任务所需的完整请求体。
func BuildStartVoiceChatRequest(cfg *config.AppConfig, taskID string) (StartVoiceChatRequest, error) {
	pair, err := cfg.TranslationPair()
	if err != nil {
		return StartVoiceChatRequest{}, err
	}

	return StartVoiceChatRequest{
		AppID:       cfg.RTCAppID,
		RoomID:      cfg.RoomID,
		TaskID:      taskID,
		AgentConfig: buildAgentConfig(cfg, pair),
		Config: StartVoiceChatSettings{
			ASRConfig:     buildASRConfig(cfg, pair),
			TTSConfig:     buildTTSConfig(cfg, pair),
			LLMConfig:     buildLLMConfig(cfg, pair),
			InterruptMode: 0,
		},
	}, nil
}

// buildAgentConfig 生成 AI 代理自身的房间配置。
func buildAgentConfig(cfg *config.AppConfig, pair translation.Pair) StartVoiceChatAgent {
	return StartVoiceChatAgent{
		TargetUserID:                    []string{cfg.UserID},
		WelcomeMessage:                  translation.WelcomeMessage(pair),
		UserID:                          cfg.AIUserID,
		EnableConversationStateCallback: true,
	}
}

// buildASRConfig 根据源语言和 VAD 配置生成 ASR 设置。
func buildASRConfig(cfg *config.AppConfig, pair translation.Pair) ASRConfig {
	return ASRConfig{
		Provider: "volcano",
		VADConfig: VADConfig{
			SilenceTime: cfg.ASRSilenceTimeMS,
			AIVAD:       cfg.ASRAIVAD,
		},
		ProviderParams: ASRProviderParams{
			Mode:        cfg.ASRMode,
			AppID:       cfg.ASRAppID,
			AccessToken: cfg.ASRAccessToken,
			Cluster:     pair.Source.ASRCluster,
		},
	}
}

// buildTTSConfig 根据目标语言生成 TTS 设置。
func buildTTSConfig(cfg *config.AppConfig, pair translation.Pair) TTSConfig {
	return TTSConfig{
		Provider: "volcano",
		ProviderParams: TTSProviderParams{
			App: TTSAppConfig{
				AppID:   cfg.TTSAppID,
				Token:   cfg.TTSAccessToken,
				Cluster: cfg.TTSCluster,
			},
			Audio: TTSAudioConfig{
				VoiceType:   pair.Target.TTSVoice,
				SpeedRatio:  1,
				PitchRatio:  1,
				VolumeRatio: 1,
			},
		},
	}
}

// buildLLMConfig 生成翻译模型使用的系统提示和上下文长度。
func buildLLMConfig(cfg *config.AppConfig, pair translation.Pair) LLMConfig {
	return LLMConfig{
		Mode:       "ArkV3",
		EndPointID: cfg.LLMEndpointID,
		SystemMessages: []string{
			translation.SystemPrompt(pair),
		},
		HistoryLength: cfg.LLMHistoryLength,
	}
}

// call 统一处理火山 OpenAPI 的签名、请求、日志和错误转换。
func (c *Client) call(ctx context.Context, action string, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set("Action", action)
	query.Set("Version", c.version)

	endpoint := c.endpoint + "?" + query.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")

	c.credentials.Sign(request)

	log.Printf("[%s] request=%s", action, logging.SanitizeString(string(body)))

	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}

	log.Printf("[%s] response=%s", action, logging.SanitizeString(string(raw)))

	var envelope openAPIEnvelope
	_ = json.Unmarshal(raw, &envelope)

	if response.StatusCode >= http.StatusBadRequest {
		message := response.Status
		if envelope.ResponseMetadata.Error != nil && envelope.ResponseMetadata.Error.Message != "" {
			message = envelope.ResponseMetadata.Error.Message
		}
		return nil, &APIError{
			Action:     action,
			StatusCode: response.StatusCode,
			Message:    message,
			Body:       logging.SanitizeString(string(raw)),
		}
	}

	if envelope.ResponseMetadata.Error != nil {
		return nil, &APIError{
			Action:     action,
			StatusCode: http.StatusBadGateway,
			Message:    envelope.ResponseMetadata.Error.Message,
			Body:       logging.SanitizeString(string(raw)),
		}
	}

	return raw, nil
}
