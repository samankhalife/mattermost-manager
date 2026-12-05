package surveys

import (
	"fmt"
	"strings"
)

// MattermostScoreActions preserves template labels exactly in interactive buttons.
func MattermostScoreActions(labels []string, callbackURL string, tokens map[int]string) []map[string]any {
	if len(labels) != 5 {
		labels = []string{"⭐", "⭐⭐", "⭐⭐⭐", "⭐⭐⭐⭐", "⭐⭐⭐⭐⭐"}
	}
	actions := make([]map[string]any, 0, 5)
	for score := 1; score <= 5; score++ {
		label := strings.TrimSpace(labels[score-1])
		if label == "" {
			label = strings.Repeat("⭐", score)
		}
		actions = append(actions, map[string]any{
			"id":   fmt.Sprintf("surveyscore%d", score),
			"name": label,
			"type": "button",
			"integration": map[string]any{
				"url":     callbackURL,
				"context": map[string]string{"token": tokens[score]},
			},
		})
	}
	return actions
}

// MattermostScoreAttachments uses one attachment per score so every action renders on its own row.
func MattermostScoreAttachments(question string, labels []string, callbackURL string, tokens map[int]string) []any {
	actions := MattermostScoreActions(labels, callbackURL, tokens)
	attachments := make([]any, 0, len(actions))
	for index, action := range actions {
		attachment := map[string]any{"actions": []any{action}}
		if index == 0 && strings.TrimSpace(question) != "" {
			attachment["text"] = strings.TrimSpace(question)
		}
		attachments = append(attachments, attachment)
	}
	return attachments
}
