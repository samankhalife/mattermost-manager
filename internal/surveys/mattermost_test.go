package surveys

import "testing"

func TestMattermostScoreAttachmentsRenderOneActionPerRow(t *testing.T) {
	labels := []string{"⭐", "⭐⭐", "⭐⭐⭐", "⭐⭐⭐⭐", "⭐⭐⭐⭐⭐"}
	attachments := MattermostScoreAttachments("Question", labels, "https://manager.example/respond", map[int]string{1: "one", 2: "two", 3: "three", 4: "four", 5: "five"})
	if len(attachments) != 5 {
		t.Fatalf("attachments = %d", len(attachments))
	}
	for index, raw := range attachments {
		attachment := raw.(map[string]any)
		actions := attachment["actions"].([]any)
		if len(actions) != 1 {
			t.Fatalf("attachment %d actions = %d", index+1, len(actions))
		}
		if index == 0 && attachment["text"] != "Question" {
			t.Fatalf("first attachment text = %v", attachment["text"])
		}
		if index > 0 {
			if _, exists := attachment["text"]; exists {
				t.Fatalf("attachment %d repeated question", index+1)
			}
		}
	}
}

func TestMattermostScoreActionsPreserveTemplateLabels(t *testing.T) {
	labels := []string{"⭐", "⭐⭐", "⭐⭐⭐", "⭐⭐⭐⭐", "⭐⭐⭐⭐⭐"}
	actions := MattermostScoreActions(labels, "https://manager.example/respond", map[int]string{1: "one", 2: "two", 3: "three", 4: "four", 5: "five"})
	if len(actions) != 5 {
		t.Fatalf("actions = %d", len(actions))
	}
	for index, action := range actions {
		if action["name"] != labels[index] {
			t.Fatalf("action %d name = %v", index+1, action["name"])
		}
		if action["id"] != "surveyscore"+string(rune('1'+index)) {
			t.Fatalf("action %d id = %v", index+1, action["id"])
		}
	}
}
