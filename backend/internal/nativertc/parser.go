package nativertc

import (
	"encoding/binary"
	"encoding/json"
	"strconv"
	"strings"

	"voice-agent-backend/internal/model"
)

type tlvPacket struct {
	Type  string
	Value string
}

type subtitleItem struct {
	UserID      string `json:"userId"`
	Text        string `json:"text"`
	Definite    bool   `json:"definite"`
	Paragraph   any    `json:"paragraph"`
	Sequence    int    `json:"sequence"`
	Language    string `json:"language"`
	Mode        int    `json:"mode"`
	Translation string `json:"translation"`
}

type subtitlePayload struct {
	Data []subtitleItem `json:"data"`
}

type conversationStage struct {
	Code        any    `json:"Code"`
	Description string `json:"Description"`
}

type conversationPayload struct {
	Stage       *conversationStage `json:"Stage"`
	Description string             `json:"Description"`
}

func normalizeBinaryMessage(message []byte, taskID string, senderUserID string, timestamp int64) []model.NormalizedEvent {
	normalized := make([]model.NormalizedEvent, 0)

	for _, packet := range parseTLV(message) {
		switch packet.Type {
		case "subv":
			var payload subtitlePayload
			if err := json.Unmarshal([]byte(packet.Value), &payload); err != nil {
				continue
			}

			for index, item := range payload.Data {
				text := strings.TrimSpace(item.Text)
				if text == "" {
					continue
				}

				segmentID := segmentID(item.Paragraph, item.Sequence, timestamp, index)
				phase := "partial"
				if item.Definite {
					phase = "final"
				}
				translationText := strings.TrimSpace(item.Translation)
				itemKind := inferKind(item, translationText)

				normalized = append(normalized, model.NormalizedEvent{
					TaskID:       taskID,
					Kind:         itemKind,
					Phase:        phase,
					Text:         text,
					SegmentID:    segmentID,
					Seq:          item.Sequence,
					Timestamp:    timestamp,
					SourceUserID: fallbackString(strings.TrimSpace(item.UserID), senderUserID),
					Language:     strings.TrimSpace(item.Language),
				})

				if translationText == "" {
					continue
				}

				normalized = append(normalized, model.NormalizedEvent{
					TaskID:       taskID,
					Kind:         "translation",
					Phase:        phase,
					Text:         translationText,
					SegmentID:    segmentID,
					Seq:          item.Sequence,
					Timestamp:    timestamp,
					SourceUserID: fallbackString(strings.TrimSpace(item.UserID), senderUserID),
				})
			}
		case "conv":
			var payload conversationPayload
			if err := json.Unmarshal([]byte(packet.Value), &payload); err != nil {
				description := strings.TrimSpace(packet.Value)
				if description == "" {
					continue
				}

				normalized = append(normalized, model.NormalizedEvent{
					TaskID:       taskID,
					Kind:         "conv",
					Phase:        "info",
					Text:         description,
					Timestamp:    timestamp,
					SourceUserID: senderUserID,
				})
				continue
			}

			description := strings.TrimSpace(payload.Description)
			code := ""
			if payload.Stage != nil {
				if description == "" {
					description = strings.TrimSpace(payload.Stage.Description)
				}
				code = toString(payload.Stage.Code)
			}
			if description == "" {
				description = strings.TrimSpace(packet.Value)
			}
			if description == "" {
				continue
			}

			text := description
			if code != "" {
				text = "[" + code + "] " + description
			}

			phase := "info"
			if looksLikeError(code, description) {
				phase = "error"
			}

			normalized = append(normalized, model.NormalizedEvent{
				TaskID:       taskID,
				Kind:         "conv",
				Phase:        phase,
				Text:         text,
				Timestamp:    timestamp,
				SourceUserID: senderUserID,
			})
		}
	}

	return normalized
}

func parseTLV(buffer []byte) []tlvPacket {
	packets := make([]tlvPacket, 0)
	for offset := 0; offset+8 <= len(buffer); {
		packetType := string(buffer[offset : offset+4])
		size := int(binary.BigEndian.Uint32(buffer[offset+4 : offset+8]))

		start := offset + 8
		end := start + size
		if size < 0 || end > len(buffer) {
			break
		}

		packets = append(packets, tlvPacket{
			Type:  packetType,
			Value: string(buffer[start:end]),
		})
		offset = end
	}
	return packets
}

func inferKind(item subtitleItem, translationText string) string {
	if translationText != "" {
		return model.EventKindSubtitle
	}

	language := strings.ToLower(strings.TrimSpace(item.Language))
	if strings.HasPrefix(language, "zh") {
		return model.EventKindTranslation
	}
	if item.Mode == 1 && language != "" && !strings.HasPrefix(language, "en") {
		return model.EventKindTranslation
	}
	return model.EventKindSubtitle
}

func looksLikeError(code string, description string) bool {
	if strings.Contains(strings.ToLower(code), "error") {
		return true
	}
	return strings.Contains(strings.ToLower(description), "error")
}

func segmentID(paragraph any, sequence int, timestamp int64, index int) string {
	switch value := paragraph.(type) {
	case string:
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	case float64:
		return strconv.FormatInt(int64(value), 10)
	}

	if sequence > 0 {
		return strconv.Itoa(sequence)
	}

	return strconv.FormatInt(timestamp, 10) + "-" + strconv.Itoa(index)
}

func toString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(typed)
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	default:
		return strings.Trim(strings.TrimSpace(toJSON(value)), "\"")
	}
}

func fallbackString(value string, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

func toJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(encoded)
}
