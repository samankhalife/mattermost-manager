package surveys

import "testing"

func TestValidateSettingsRejectsFrontendCallbackURL(t *testing.T) {
	settings := Settings{
		CallbackBaseURL:         "http://localhost:5173",
		LowScoreThreshold:       2,
		SatisfiedScoreThreshold: 4,
		ConversationExpiryHours: 72,
		CampaignExpiryDays:      7,
		DeliveryBatchSize:       20,
		DeliveryRatePerMinute:   30,
	}
	if err := validateSettings(settings); err == nil {
		t.Fatal("expected frontend callback URL to be rejected")
	}
	settings.CallbackBaseURL = "http://host.docker.internal:8081"
	if err := validateSettings(settings); err != nil {
		t.Fatalf("manager API callback URL rejected: %v", err)
	}
}
