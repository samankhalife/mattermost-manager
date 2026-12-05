package httpapi

import (
	"net/http/httptest"
	"testing"
)

func TestSameOriginUsesForwardedHost(t *testing.T) {
	request := httptest.NewRequest("GET", "http://127.0.0.1:8080/api/v1/realtime", nil)
	request.Host = "127.0.0.1:8080"
	request.Header.Set("Origin", "https://mm.example.com")
	request.Header.Set("X-Forwarded-Proto", "https")
	request.Header.Set("X-Forwarded-Host", "mm.example.com")
	if !sameOrigin(request) {
		t.Fatal("expected forwarded public origin to be accepted")
	}
}

func TestSameOriginRejectsForwardedCrossOrigin(t *testing.T) {
	request := httptest.NewRequest("GET", "http://127.0.0.1:8080/api/v1/realtime", nil)
	request.Header.Set("Origin", "https://attacker.example")
	request.Header.Set("X-Forwarded-Proto", "https")
	request.Header.Set("X-Forwarded-Host", "mm.example.com")
	if sameOrigin(request) {
		t.Fatal("expected cross-origin WebSocket request to be rejected")
	}
}

func TestFirstForwardedValue(t *testing.T) {
	if got := firstForwardedValue(" mm.example.com, proxy.internal "); got != "mm.example.com" {
		t.Fatalf("firstForwardedValue()=%q", got)
	}
}
