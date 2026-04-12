package translation

import (
	"fmt"
	"strings"
)

const (
	DefaultSourceLanguage = "en"
	DefaultTargetLanguage = "zh"
)

type Language struct {
	Code       string
	Name       string
	ASRCluster string
	TTSVoice   string
}

type Pair struct {
	Source Language
	Target Language
}

var supportedLanguages = map[string]Language{
	"zh": {
		Code:       "zh",
		Name:       "Chinese",
		ASRCluster: "volcengine_streaming",
		TTSVoice:   "zh_female_qingxinnvsheng_uranus_bigtts",
	},
	"en": {
		Code:       "en",
		Name:       "English",
		ASRCluster: "volcengine_streaming_en",
		TTSVoice:   "en_male_tim_uranus_bigtts",
	},
	"ja": {
		Code:       "ja",
		Name:       "Japanese",
		ASRCluster: "volcengine_streaming_ja",
		TTSVoice:   "multi_female_sophie_conversation_wvae_bigtts",
	},
	"es": {
		Code:       "es",
		Name:       "Spanish",
		ASRCluster: "volcengine_streaming_es_mx",
		TTSVoice:   "multi_female_maomao_conversation_wvae_bigtts",
	},
}

var aliases = map[string]string{
	"zh":      "zh",
	"zh-cn":   "zh",
	"zh-hans": "zh",
	"en":      "en",
	"en-us":   "en",
	"en-gb":   "en",
	"ja":      "ja",
	"ja-jp":   "ja",
	"jp":      "ja",
	"es":      "es",
	"es-mx":   "es",
	"es-es":   "es",
	"es-419":  "es",
}

func SupportedLanguageCodes() []string {
	return []string{"zh", "en", "ja", "es"}
}

// ResolveLanguage 将用户输入语言代码标准化并验证
func ResolveLanguage(raw string) (Language, error) {
	normalized := normalizeCode(raw)
	canonical, ok := aliases[normalized]
	if !ok {
		return Language{}, fmt.Errorf(
			"unsupported language %q, supported values: %s",
			strings.TrimSpace(raw),
			strings.Join(SupportedLanguageCodes(), ", "),
		)
	}

	language, ok := supportedLanguages[canonical]
	if !ok {
		return Language{}, fmt.Errorf("language %q is not configured", canonical)
	}

	return language, nil
}

// ResolvePair 验证语言并构建 Pair 结构体
func ResolvePair(sourceRaw string, targetRaw string) (Pair, error) {
	source, err := ResolveLanguage(sourceRaw)
	if err != nil {
		return Pair{}, fmt.Errorf("invalid source language: %w", err)
	}

	target, err := ResolveLanguage(targetRaw)
	if err != nil {
		return Pair{}, fmt.Errorf("invalid target language: %w", err)
	}

	if source.Code == target.Code {
		return Pair{}, fmt.Errorf("source and target languages must be different")
	}

	return Pair{
		Source: source,
		Target: target,
	}, nil
}

func WelcomeMessage(pair Pair) string {
	switch pair.Target.Code {
	case "zh":
		return "实时翻译已就绪，请开始说话。"
	case "en":
		return "Realtime translation is ready. You can start speaking."
	case "ja":
		return "リアルタイム翻訳の準備ができました。話してください。"
	case "es":
		return "La traduccion en tiempo real esta lista. Puedes empezar a hablar."
	default:
		return fmt.Sprintf(
			"Realtime translation is ready. Source language: %s. Target language: %s.",
			pair.Source.Name,
			pair.Target.Name,
		)
	}
}

func SystemPrompt(pair Pair) string {
	return fmt.Sprintf(
		"You are a real-time interpreter. Translate the user's %s speech into %s accurately and naturally. Output only the %s translation. Do not add explanations, speaker labels, notes, or markdown.",
		pair.Source.Name,
		pair.Target.Name,
		pair.Target.Name,
	)
}

func normalizeCode(raw string) string {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	normalized = strings.ReplaceAll(normalized, "_", "-")
	return normalized
}
