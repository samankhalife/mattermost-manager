package auth

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func testService(t *testing.T) *Service {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	service := &Service{cfg: Config{Issuer: "issuer", Audience: "audience", ActiveKID: "key-1", PrivateKey: private, PublicKeys: map[string]ed25519.PublicKey{"key-1": public}, AccessTTL: 10 * time.Minute, RefreshTTL: 7 * 24 * time.Hour, ClockSkew: 30 * time.Second, WSTicketTTL: 30 * time.Second}, now: time.Now}
	return service
}

func TestAccessTokenRoundTrip(t *testing.T) {
	s := testService(t)
	now := time.Now().UTC().Truncate(time.Second)
	claims, err := s.newClaims(42, 3, "session", AccessType, now, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := s.sign(claims)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.parse(raw, AccessType)
	if err != nil {
		t.Fatal(err)
	}
	if got.Subject != "42" || got.SessionID != "session" || got.AuthVersion != 3 || got.Type != AccessType {
		t.Fatalf("claims=%+v", got)
	}
}

func TestRejectsWrongTypeAndAlgorithm(t *testing.T) {
	s := testService(t)
	claims, _ := s.newClaims(1, 1, "session", RefreshType, time.Now().UTC(), time.Hour)
	raw, _ := s.sign(claims)
	if _, err := s.parse(raw, AccessType); err == nil {
		t.Fatal("accepted refresh token as access")
	}

	none := jwt.NewWithClaims(jwt.SigningMethodNone, claims)
	none.Header["kid"] = "key-1"
	raw, _ = none.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := s.parse(raw, RefreshType); err == nil {
		t.Fatal("accepted alg=none")
	}
}

func TestHasPermission(t *testing.T) {
	p := Principal{Permissions: map[string]struct{}{"catalog.users.manage": {}}}
	if !p.HasPermission("catalog.users.view") || !p.HasPermission("catalog.users.manage") || p.HasPermission("catalog.teams.view") {
		t.Fatalf("unexpected permission behavior")
	}
	if !(Principal{SuperAdmin: true}).HasPermission("anything.view") {
		t.Fatal("super admin denied")
	}
}

func TestHashAndBounded(t *testing.T) {
	if hashValue("a") == hashValue("b") || len(hashValue("a")) != 64 {
		t.Fatal("invalid token hash")
	}
	if bounded("abcdef", 3) != "abc" {
		t.Fatal("bounded failed")
	}
}
