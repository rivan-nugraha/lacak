package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

func NewRouter(apiKey string) http.Handler {
	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(protectAPI(apiKey))
	router.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	return router
}

func protectAPI(apiKey string) gin.HandlerFunc {
	expected := sha256.Sum256([]byte(apiKey))
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if path != "/v1" && !strings.HasPrefix(path, "/v1/") {
			c.Next()
			return
		}

		headers := c.Request.Header.Values("Authorization")
		if len(headers) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		token, ok := strings.CutPrefix(headers[0], "Bearer ")
		if !ok || len(token) != 43 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		actual := sha256.Sum256([]byte(token))
		if subtle.ConstantTimeCompare(actual[:], expected[:]) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		c.Next()
	}
}
