package middleware

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// RectifySampling runs after body observation and duplicate-field checks, but
// before composite routing changes the client's model name.
func RectifySampling(settings *service.SettingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if settings == nil || c.Request.Method != http.MethodPost {
			return
		}
		switch c.FullPath() {
		case "/v1/messages", "/v1/messages/count_tokens", "/messages/count_tokens",
			"/antigravity/v1/messages", "/antigravity/v1/messages/count_tokens",
			"/v1/chat/completions", "/chat/completions",
			"/v1/responses", "/responses", "/backend-api/codex/responses",
			"/v1/responses/*subpath", "/responses/*subpath", "/backend-api/codex/responses/*subpath":
		default:
			return
		}
		// RejectConflictingRequestFields already read and restored this buffer.
		preread, ok := c.Request.Body.(*httputil.PrereadBody)
		key, authenticated := GetAPIKeyFromContext(c)
		if !ok || !authenticated || key == nil {
			return
		}
		var groupID int64
		if key.GroupID != nil {
			groupID = *key.GroupID
		} else if key.Group != nil {
			groupID = key.Group.ID
		}
		body := preread.Bytes()
		ctx, filtered, err := settings.RectifySampling(c.Request.Context(), groupID, body)
		if err != nil {
			if !RejectRequestBodyReadError(c, "middleware.sampling_rectifier", err) {
				writeGatewayInvalidRequest(c, http.StatusBadRequest, "Failed to remove sampling parameters")
				c.Abort()
			}
			return
		}
		if ctx != c.Request.Context() {
			c.Request = c.Request.WithContext(ctx)
		}
		if len(filtered) != len(body) {
			requestmodel.ResetRequestBody(c.Request, filtered)
		}
	}
}
