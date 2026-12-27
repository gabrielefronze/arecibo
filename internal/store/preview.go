package store

import (
	"encoding/json"
	"strings"
)

func previewText(text, attachmentsJSON string) string {
	if strings.TrimSpace(text) != "" {
		return text
	}
	var atts []struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal([]byte(attachmentsJSON), &atts); err != nil || len(atts) == 0 {
		return ""
	}
	switch atts[0].Kind {
	case "image":
		return "Photo"
	case "video":
		return "Video"
	case "audio":
		return "Audio"
	case "sticker":
		return "Sticker"
	default:
		return "File"
	}
}
