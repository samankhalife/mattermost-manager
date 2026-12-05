package integrations

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"strings"
)

const EncryptionKeySize = 32

type Encryptor struct {
	aead       cipher.AEAD
	keyVersion int
	random     io.Reader
}

func NewEncryptor(key []byte, keyVersion int) (*Encryptor, error) {
	if len(key) != EncryptionKeySize {
		return nil, errors.New("integration encryption key must be exactly 32 bytes")
	}
	if keyVersion < 1 {
		return nil, errors.New("integration encryption key version must be positive")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("initialize integration credential encryption")
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errors.New("initialize integration credential envelope")
	}
	return &Encryptor{aead: aead, keyVersion: keyVersion, random: rand.Reader}, nil
}

func (e *Encryptor) Encrypt(plaintext string, associatedData []byte) (EncryptedCredential, error) {
	if e == nil || e.aead == nil {
		return EncryptedCredential{}, errors.New("integration credential encryption is unavailable")
	}
	secret := strings.TrimSpace(plaintext)
	if secret == "" {
		return EncryptedCredential{}, errors.New("integration credential is required")
	}
	nonce := make([]byte, e.aead.NonceSize())
	if _, err := io.ReadFull(e.random, nonce); err != nil {
		return EncryptedCredential{}, errors.New("generate integration credential nonce")
	}
	return EncryptedCredential{
		Ciphertext: e.aead.Seal(nil, nonce, []byte(secret), associatedData),
		Nonce:      nonce,
		KeyVersion: e.keyVersion,
		Hint:       credentialHint(secret),
	}, nil
}

func (e *Encryptor) Decrypt(value EncryptedCredential, associatedData []byte) (string, error) {
	if e == nil || e.aead == nil {
		return "", errors.New("integration credential encryption is unavailable")
	}
	if value.KeyVersion != e.keyVersion {
		return "", errors.New("integration credential key version is unavailable")
	}
	if len(value.Nonce) != e.aead.NonceSize() || len(value.Ciphertext) == 0 {
		return "", errors.New("integration credential envelope is invalid")
	}
	plaintext, err := e.aead.Open(nil, value.Nonce, value.Ciphertext, associatedData)
	if err != nil {
		return "", errors.New("decrypt integration credential")
	}
	return string(plaintext), nil
}

func credentialAAD(integrationID int64, typ CredentialType) []byte {
	return []byte(fmt.Sprintf("integration:%d:credential:%s", integrationID, typ))
}

func credentialHint(secret string) string {
	runes := []rune(secret)
	if len(runes) <= 4 {
		return "••••"
	}
	return "••••" + string(runes[len(runes)-4:])
}
