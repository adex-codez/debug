package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const UserIDKey = "userID"

type tokenValidator interface {
	CurrentUser(ctx context.Context, token string) (string, error)
}

func Auth(validator tokenValidator) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := bearer(c)
		if token == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid session"})
			return
		}

		userID, err := validator.CurrentUser(c.Request.Context(), token)
		if err != nil {
			slog.InfoContext(c.Request.Context(), "authentication outcome",
				"correlation_id", c.GetHeader("X-Correlation-ID"),
				"operation", "middleware",
				"outcome", "invalid_token",
			)
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid session"})
			return
		}

		c.Set(UserIDKey, userID)
		c.Next()
	}
}

func bearer(c *gin.Context) string {
	value := c.GetHeader("Authorization")
	if !strings.HasPrefix(value, "Bearer ") {
		return ""
	}
	return strings.TrimPrefix(value, "Bearer ")
}
