package handler

import (
	"strings"

	"github.com/gin-gonic/gin"
)

// varyAcceptLanguage preserves other cache dimensions and avoids duplicate tokens.
func varyAcceptLanguage(c *gin.Context) {
	for _, value := range c.Writer.Header().Values("Vary") {
		for _, token := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(token), "Accept-Language") {
				return
			}
		}
	}
	c.Writer.Header().Add("Vary", "Accept-Language")
}
