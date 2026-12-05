package auth

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// LoadEd25519Keys loads one active private key and all trusted public keys by filename-derived kid.
func LoadEd25519Keys(privateFile, publicDir, activeKID string) (ed25519.PrivateKey, map[string]ed25519.PublicKey, error) {
	privateBody, err := os.ReadFile(privateFile)
	if err != nil {
		return nil, nil, fmt.Errorf("read JWT private key: %w", err)
	}
	privateKey, err := parsePrivateKey(privateBody)
	if err != nil {
		return nil, nil, err
	}
	entries, err := os.ReadDir(publicDir)
	if err != nil {
		return nil, nil, fmt.Errorf("read JWT public key directory: %w", err)
	}
	keys := map[string]ed25519.PublicKey{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		body, readErr := os.ReadFile(filepath.Join(publicDir, entry.Name()))
		if readErr != nil {
			return nil, nil, readErr
		}
		key, parseErr := parsePublicKey(body)
		if parseErr != nil {
			return nil, nil, fmt.Errorf("parse JWT public key %s: %w", entry.Name(), parseErr)
		}
		kid := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		keys[kid] = key
	}
	active := keys[activeKID]
	if len(active) != ed25519.PublicKeySize || !active.Equal(privateKey.Public()) {
		return nil, nil, fmt.Errorf("JWT active public key %q does not match private key", activeKID)
	}
	return privateKey, keys, nil
}

func parsePrivateKey(body []byte) (ed25519.PrivateKey, error) {
	block, _ := pem.Decode(body)
	if block == nil {
		return nil, fmt.Errorf("JWT private key is not PEM")
	}
	value, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse JWT PKCS8 private key: %w", err)
	}
	key, ok := value.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("JWT private key must be Ed25519")
	}
	return key, nil
}

func parsePublicKey(body []byte) (ed25519.PublicKey, error) {
	block, _ := pem.Decode(body)
	if block == nil {
		return nil, fmt.Errorf("JWT public key is not PEM")
	}
	value, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := value.(ed25519.PublicKey)
	if !ok {
		return nil, fmt.Errorf("JWT public key must be Ed25519")
	}
	return key, nil
}
