package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/analytics"
	"github.com/samankhalife/mattermost-manager/internal/auth"
)

func TestAnalyticsFilterValidatesCustomRangeAndUserScope(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for name, raw := range map[string]string{
		"missing custom range": "/?preset=custom&timezone=UTC",
		"invalid timezone":     "/?preset=monthly&timezone=Nowhere%2FInvalid",
		"missing scope id":     "/?scope=agent",
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodGet, raw, nil)
			if _, err := analyticsFilter(c); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestAnalyticsGroupedFilterAllowsDimensionWithoutScopeID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/?preset=monthly&timezone=UTC&scope=agent", nil)
	filter, err := analyticsGroupedFilter(c)
	if err != nil {
		t.Fatal(err)
	}
	if filter.Scope != analytics.ScopeAgent || filter.ScopeID != "" {
		t.Fatalf("unexpected grouped filter: %+v", filter)
	}
}

func TestAnalyticsFilterRejectsReversedAndOversizedCustomRanges(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, raw := range []string{
		"/?preset=custom&timezone=UTC&from=2026-02-01T00:00:00Z&to=2026-01-01T00:00:00Z",
		"/?preset=custom&timezone=UTC&from=2020-01-01T00:00:00Z&to=2026-01-02T00:00:00Z",
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, raw, nil)
		if _, err := analyticsFilter(c); err == nil {
			t.Fatalf("expected validation error for %s", raw)
		}
	}
}

func TestRequireAnalyticsUserScope(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	c.Request = withPrincipal(request, auth.Principal{AgentID: 1, Permissions: map[string]struct{}{}})
	if requireAnalyticsUserScope(c, analytics.Filter{Scope: analytics.ScopeUser}) {
		t.Fatal("user scope accepted without permission")
	}

	c, _ = gin.CreateTestContext(httptest.NewRecorder())
	c.Request = withPrincipal(request, auth.Principal{AgentID: 1, Permissions: map[string]struct{}{"analytics.user-data.view": {}}})
	if !requireAnalyticsUserScope(c, analytics.Filter{Scope: analytics.ScopeUser}) {
		t.Fatal("user scope rejected with permission")
	}
}
