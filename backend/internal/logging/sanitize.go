package logging

import (
	"encoding/json"
	"regexp"
)

var sensitivePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)("?(?:accessToken|accessKey|secretKey|appKey|token|authorization)"?\s*[:=]\s*)"[^"]*"`),
	regexp.MustCompile(`(?i)("?(?:accessToken|accessKey|secretKey|appKey|token|authorization)"?\s*[:=]\s*)'[^']*'`),
}

func SanitizeString(input string) string {
	output := input
	for _, pattern := range sensitivePatterns {
		output = pattern.ReplaceAllString(output, `${1}"***"`)
	}
	return output
}

func SanitizeAny(value any) any {
	if value == nil {
		return nil
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return nil
	}

	safe := SanitizeString(string(raw))

	var decoded any
	if err := json.Unmarshal([]byte(safe), &decoded); err != nil {
		return safe
	}

	return decoded
}
