package integrations

import (
	"encoding/json"
	"testing"
)

func TestValidateCreateNormalizesURLsAndDefaultsConfiguration(t *testing.T) {
	input := CreateInput{Name: "  Organization Jira  ", Provider: ProviderJiraCloud, BaseURL: "https://jira.example.test/", PublicURL: "https://tickets.example.test/", ActorID: 7}
	if err := ValidateCreate(&input); err != nil {
		t.Fatal(err)
	}
	if input.Name != "Organization Jira" || input.BaseURL != "https://jira.example.test" || input.PublicURL != "https://tickets.example.test" {
		t.Fatalf("unexpected normalized input: %+v", input)
	}
	if string(input.Configuration) != "{}" {
		t.Fatalf("configuration=%s", input.Configuration)
	}
}

func TestValidateCreateRejectsUnsafeURLsAndProviders(t *testing.T) {
	for _, input := range []CreateInput{
		{Name: "Jira", Provider: ProviderJiraCloud, BaseURL: "http://jira.example.test", ActorID: 1},
		{Name: "Jira", Provider: ProviderJiraCloud, BaseURL: "https://user:pass@jira.example.test", ActorID: 1},
		{Name: "Jira", Provider: "other", BaseURL: "https://jira.example.test", ActorID: 1},
		{Name: "Jira", Provider: ProviderJiraCloud, BaseURL: "https://jira.example.test?token=bad", ActorID: 1},
	} {
		if err := ValidateCreate(&input); err == nil {
			t.Fatalf("expected validation error for %+v", input)
		}
	}
}

func TestCredentialTypesAreProviderSpecific(t *testing.T) {
	if !CredentialJiraAPIToken.ValidFor(ProviderJiraCloud) || CredentialJiraAPIToken.ValidFor(ProviderMattermost) {
		t.Fatal("jira token provider validation failed")
	}
	if !CredentialMattermostToken.ValidFor(ProviderMattermost) || CredentialMattermostToken.ValidFor(ProviderJiraCloud) {
		t.Fatal("mattermost token provider validation failed")
	}
	if !CredentialWebhookSecret.ValidFor(ProviderJiraCloud) || !CredentialWebhookSecret.ValidFor(ProviderMattermost) {
		t.Fatal("webhook secret must be available to both providers")
	}
}

func TestValidateCreateRejectsInvalidConfiguration(t *testing.T) {
	input := CreateInput{Name: "Jira", Provider: ProviderJiraCloud, BaseURL: "https://jira.example.test", ActorID: 1, Configuration: json.RawMessage(`{`)}
	if err := ValidateCreate(&input); err == nil {
		t.Fatal("expected invalid JSON error")
	}
}
