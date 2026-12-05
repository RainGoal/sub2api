package admin

import (
	"net/url"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// Lookup returns one user by an exact identifier.
// GET /api/v1/admin/users/lookup
func (h *UserHandler) Lookup(c *gin.Context) {
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		response.ErrorFrom(c, service.ErrInvalidUserLookup)
		return
	}

	var field, value string
	for _, candidate := range []string{"id", "email", "username", "identifier"} {
		values, ok := query[candidate]
		if !ok {
			continue
		}
		if field != "" || len(values) != 1 {
			response.ErrorFrom(c, service.ErrInvalidUserLookup)
			return
		}
		field, value = candidate, strings.TrimSpace(values[0])
	}
	if value == "" {
		response.ErrorFrom(c, service.ErrInvalidUserLookup)
		return
	}

	user, err := h.adminService.LookupUser(c.Request.Context(), field, value)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, adminUserResponse(c, user))
}
