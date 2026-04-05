package transcript

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"voice-agent-backend/internal/config"
)

const DefaultRecognizeEndpoint = "https://openspeech.bytedance.com/api/v3/auc/bigmodel/recognize/flash"
const DefaultResourceID = "volc.bigasr.auc_turbo"

type Client struct {
	httpClient *http.Client
	endpoint   string
}

type RecognizeRequest struct {
	User    RecognizeUser    `json:"user"`
	Audio   RecognizeAudio   `json:"audio"`
	Request RecognizeOptions `json:"request"`
}

type RecognizeUser struct {
	UID string `json:"uid"`
}

type RecognizeAudio struct {
	Data string `json:"data,omitempty"`
	URL  string `json:"url,omitempty"`
}

type RecognizeOptions struct {
	ModelName      string `json:"model_name"`
	EnableITN      bool   `json:"enable_itn,omitempty"`
	EnablePunc     bool   `json:"enable_punc,omitempty"`
	EnableDDC      bool   `json:"enable_ddc,omitempty"`
	ShowUtterances bool   `json:"show_utterances,omitempty"`
}

type RecognizeResponse struct {
	AudioInfo struct {
		Duration int `json:"duration"`
	} `json:"audio_info"`
	Result RecognizeResult `json:"result"`
}

type RecognizeResult struct {
	Text       string               `json:"text"`
	Additions  map[string]string    `json:"additions,omitempty"`
	Utterances []RecognizeUtterance `json:"utterances,omitempty"`
}

type RecognizeUtterance struct {
	StartTime int    `json:"start_time"`
	EndTime   int    `json:"end_time"`
	Text      string `json:"text"`
}

type APIError struct {
	StatusCode    int
	APIStatusCode string
	APIMessage    string
	Body          string
}

func (e *APIError) Error() string {
	if e.APIStatusCode != "" || e.APIMessage != "" {
		if strings.TrimSpace(e.Body) != "" {
			return fmt.Sprintf("transcript api failed: status=%d apiCode=%s apiMessage=%s body=%s", e.StatusCode, e.APIStatusCode, e.APIMessage, strings.TrimSpace(e.Body))
		}
		return fmt.Sprintf("transcript api failed: status=%d apiCode=%s apiMessage=%s", e.StatusCode, e.APIStatusCode, e.APIMessage)
	}
	if strings.TrimSpace(e.Body) != "" {
		return fmt.Sprintf("transcript api failed: status=%d body=%s", e.StatusCode, strings.TrimSpace(e.Body))
	}
	return fmt.Sprintf("transcript api failed: status=%d", e.StatusCode)
}

func NewClient(cfg *config.AppConfig) *Client {
	endpoint := strings.TrimSpace(cfg.ASRFileEndpoint)
	if endpoint == "" {
		endpoint = DefaultRecognizeEndpoint
	}

	return &Client{
		httpClient: &http.Client{Timeout: 5 * time.Minute},
		endpoint:   endpoint,
	}
}

func (c *Client) RecognizeFile(ctx context.Context, cfg *config.AppConfig, filePath string) (*RecognizeResponse, error) {
	audioBytes, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read audio file failed: %w", err)
	}

	requestBody := RecognizeRequest{
		User: RecognizeUser{
			UID: chooseFirstNonEmpty(strings.TrimSpace(cfg.ASRAppID), strings.TrimSpace(cfg.UserID), "mini-tmk-agent"),
		},
		Audio: RecognizeAudio{
			Data: base64.StdEncoding.EncodeToString(audioBytes),
		},
		Request: RecognizeOptions{
			ModelName:      chooseFirstNonEmpty(strings.TrimSpace(cfg.ASRMode), "bigmodel"),
			EnableITN:      true,
			EnablePunc:     true,
			EnableDDC:      true,
			ShowUtterances: true,
		},
	}

	payload, err := json.Marshal(requestBody)
	if err != nil {
		return nil, fmt.Errorf("marshal transcript request failed: %w", err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Api-Resource-Id", DefaultResourceID)
	request.Header.Set("X-Api-Request-Id", uuid.NewString())
	request.Header.Set("X-Api-Sequence", "-1")

	if err := applyAuthHeaders(request, cfg); err != nil {
		return nil, err
	}

	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("read transcript response failed: %w", err)
	}

	apiStatusCode := strings.TrimSpace(response.Header.Get("X-Api-Status-Code"))
	apiMessage := strings.TrimSpace(response.Header.Get("X-Api-Message"))
	if response.StatusCode >= http.StatusBadRequest || (apiStatusCode != "" && apiStatusCode != "20000000") {
		return nil, &APIError{
			StatusCode:    response.StatusCode,
			APIStatusCode: apiStatusCode,
			APIMessage:    apiMessage,
			Body:          string(raw),
		}
	}

	var result RecognizeResponse
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, fmt.Errorf("decode transcript response failed: %w", err)
	}

	return &result, nil
}

func WriteOutput(path string, response *RecognizeResponse) error {
	if response == nil {
		return fmt.Errorf("transcript response is nil")
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create output directory failed: %w", err)
	}

	extension := strings.ToLower(filepath.Ext(path))
	var content []byte
	var err error

	if extension == ".json" {
		content, err = json.MarshalIndent(response, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal transcript output failed: %w", err)
		}
		content = append(content, '\n')
	} else {
		text := strings.TrimSpace(response.Result.Text)
		if text == "" {
			lines := make([]string, 0, len(response.Result.Utterances))
			for _, utterance := range response.Result.Utterances {
				utteranceText := strings.TrimSpace(utterance.Text)
				if utteranceText == "" {
					continue
				}
				lines = append(lines, utteranceText)
			}
			text = strings.Join(lines, "\n")
		}
		content = []byte(text)
		if len(content) == 0 || content[len(content)-1] != '\n' {
			content = append(content, '\n')
		}
	}

	if err := os.WriteFile(path, content, 0o644); err != nil {
		return fmt.Errorf("write transcript output failed: %w", err)
	}

	return nil
}

func DefaultOutputPath(filePath string) string {
	extension := filepath.Ext(filePath)
	base := strings.TrimSuffix(filePath, extension)
	return base + ".txt"
}

func applyAuthHeaders(request *http.Request, cfg *config.AppConfig) error {
	apiKey := strings.TrimSpace(cfg.ASRAPIKey)
	if apiKey != "" {
		request.Header.Set("X-Api-Key", apiKey)
		return nil
	}

	appID := strings.TrimSpace(cfg.ASRAppID)
	accessToken := strings.TrimSpace(cfg.ASRAccessToken)
	if appID == "" || accessToken == "" {
		return fmt.Errorf("transcript auth is not configured, fill asrApiKey or both asrAppId and asrAccessToken")
	}

	request.Header.Set("X-Api-App-Key", appID)
	request.Header.Set("X-Api-Access-Key", accessToken)
	return nil
}

func chooseFirstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
