package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/samankhalife/mattermost-manager/internal/auth"
)

type browserPrincipal = auth.Principal

func principalHasPermission(principal auth.Principal, slug string) bool {
	return principal.HasPermission(slug)
}

func viewPermissionFor(manage string) string {
	if len(manage) > 7 && manage[len(manage)-7:] == ".manage" {
		return manage[:len(manage)-7] + ".view"
	}
	return manage
}

func (h handler) browserPrincipal(r *http.Request) (auth.Principal, bool) {
	return requestPrincipal(r)
}

func (h handler) hasSectionPermission(r *http.Request, slug string) bool {
	principal, ok := requestPrincipal(r)
	return ok && principal.HasPermission(slug)
}

func (h handler) requireSection(c *gin.Context, slug string) bool {
	if _, ok := requestPrincipal(c.Request); !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"message": "unauthenticated"})
		return false
	}
	if h.hasSectionPermission(c.Request, slug) {
		return true
	}
	c.JSON(http.StatusForbidden, gin.H{"message": "forbidden"})
	return false
}
