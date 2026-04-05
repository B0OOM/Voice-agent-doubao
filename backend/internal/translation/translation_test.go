package translation

import "testing"

func TestResolveLanguageAliases(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		input       string
		wantCode    string
		wantName    string
		wantCluster string
		wantTTS     string
	}{
		{input: "zh", wantCode: "zh", wantName: "Chinese", wantCluster: "volcengine_streaming", wantTTS: "zh_female_qingxinnvsheng_uranus_bigtts"},
		{input: "ZH_CN", wantCode: "zh", wantName: "Chinese", wantCluster: "volcengine_streaming", wantTTS: "zh_female_qingxinnvsheng_uranus_bigtts"},
		{input: "en-us", wantCode: "en", wantName: "English", wantCluster: "volcengine_streaming_en", wantTTS: "en_male_tim_uranus_bigtts"},
		{input: "ja-JP", wantCode: "ja", wantName: "Japanese", wantCluster: "volcengine_streaming_ja", wantTTS: "multi_female_sophie_conversation_wvae_bigtts"},
		{input: "es-mx", wantCode: "es", wantName: "Spanish", wantCluster: "volcengine_streaming_es_mx", wantTTS: "multi_female_maomao_conversation_wvae_bigtts"},
	}

	for _, testCase := range testCases {
		testCase := testCase
		t.Run(testCase.input, func(t *testing.T) {
			t.Parallel()

			language, err := ResolveLanguage(testCase.input)
			if err != nil {
				t.Fatalf("ResolveLanguage(%q) returned error: %v", testCase.input, err)
			}
			if language.Code != testCase.wantCode {
				t.Fatalf("unexpected code: got %s want %s", language.Code, testCase.wantCode)
			}
			if language.Name != testCase.wantName {
				t.Fatalf("unexpected name: got %s want %s", language.Name, testCase.wantName)
			}
			if language.ASRCluster != testCase.wantCluster {
				t.Fatalf("unexpected cluster: got %s want %s", language.ASRCluster, testCase.wantCluster)
			}
			if language.TTSVoice != testCase.wantTTS {
				t.Fatalf("unexpected tts voice: got %s want %s", language.TTSVoice, testCase.wantTTS)
			}
		})
	}
}

func TestResolvePairSupportsAllDistinctPairs(t *testing.T) {
	t.Parallel()

	codes := SupportedLanguageCodes()
	for _, source := range codes {
		for _, target := range codes {
			if source == target {
				continue
			}

			pair, err := ResolvePair(source, target)
			if err != nil {
				t.Fatalf("expected %s -> %s to be supported, got %v", source, target, err)
			}
			if pair.Source.Code != source {
				t.Fatalf("unexpected source code: got %s want %s", pair.Source.Code, source)
			}
			if pair.Target.Code != target {
				t.Fatalf("unexpected target code: got %s want %s", pair.Target.Code, target)
			}
		}
	}
}

func TestResolvePairRejectsSameLanguage(t *testing.T) {
	t.Parallel()

	if _, err := ResolvePair("en", "en-us"); err == nil {
		t.Fatal("expected same language pair to be rejected")
	}
}

func TestResolvePairRejectsUnsupportedLanguage(t *testing.T) {
	t.Parallel()

	if _, err := ResolvePair("fr", "zh"); err == nil {
		t.Fatal("expected unsupported language to be rejected")
	}
}
