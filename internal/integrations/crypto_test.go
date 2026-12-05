package integrations

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestEncryptorUsesUniqueNoncesAndAuthenticatedContext(t *testing.T) {
	encryptor, err := NewEncryptor(bytes.Repeat([]byte{1}, EncryptionKeySize), 1)
	if err != nil {
		t.Fatal(err)
	}
	first, err := encryptor.Encrypt("top-secret-value", credentialAAD(4, CredentialJiraAPIToken))
	if err != nil {
		t.Fatal(err)
	}
	second, err := encryptor.Encrypt("top-secret-value", credentialAAD(4, CredentialJiraAPIToken))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(first.Nonce, second.Nonce) || bytes.Equal(first.Ciphertext, second.Ciphertext) {
		t.Fatal("expected randomized credential envelopes")
	}
	plain, err := encryptor.Decrypt(first, credentialAAD(4, CredentialJiraAPIToken))
	if err != nil || plain != "top-secret-value" {
		t.Fatalf("decrypt=%q err=%v", plain, err)
	}
	if _, err := encryptor.Decrypt(first, credentialAAD(5, CredentialJiraAPIToken)); err == nil {
		t.Fatal("expected associated data mismatch to fail")
	}
}

func TestEncryptorRejectsWrongKeyAndInvalidConfiguration(t *testing.T) {
	if _, err := NewEncryptor(nil, 1); err == nil {
		t.Fatal("expected missing key error")
	}
	if _, err := NewEncryptor(bytes.Repeat([]byte{1}, EncryptionKeySize), 0); err == nil {
		t.Fatal("expected invalid version error")
	}
	first, _ := NewEncryptor(bytes.Repeat([]byte{1}, EncryptionKeySize), 1)
	wrong, _ := NewEncryptor(bytes.Repeat([]byte{2}, EncryptionKeySize), 1)
	value, _ := first.Encrypt("secret", credentialAAD(1, CredentialMattermostToken))
	if _, err := wrong.Decrypt(value, credentialAAD(1, CredentialMattermostToken)); err == nil {
		t.Fatal("expected wrong key failure")
	}
}

func TestCredentialDTOAndIntegrationNeverMarshalSecrets(t *testing.T) {
	value := Integration{ID: 1, Credentials: []CredentialDTO{{Type: CredentialJiraAPIToken, Configured: true, Hint: "••••alue"}}}
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if strings.Contains(text, "top-secret") || strings.Contains(text, "ciphertext") || strings.Contains(text, "nonce") {
		t.Fatalf("secret envelope leaked: %s", text)
	}
	if !strings.Contains(text, "configured") {
		t.Fatalf("redacted credential metadata missing: %s", text)
	}
}
