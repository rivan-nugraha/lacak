package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/skip2/go-qrcode"

	"lacak/internal/config"
	"lacak/internal/whatsapp"
)

type pairingService interface {
	Start() error
	Status() whatsapp.Status
	QR() (string, error)
}

func NewRouter(keys config.APIKeys, pairing pairingService) http.Handler {
	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(protectAPI(keys))
	router.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	router.POST("/v1/whatsapp/pairing", func(c *gin.Context) {
		if err := pairing.Start(); err != nil {
			switch {
			case errors.Is(err, whatsapp.ErrRateLimited):
				c.Header("Retry-After", "10")
				c.JSON(http.StatusTooManyRequests, gin.H{"error": "rate_limited"})
			case errors.Is(err, whatsapp.ErrAlreadyStarted), errors.Is(err, whatsapp.ErrRestartRequired):
				c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			default:
				c.JSON(http.StatusInternalServerError, gin.H{"error": "pairing_failed"})
			}
			return
		}
		c.JSON(http.StatusAccepted, pairing.Status())
	})
	router.GET("/v1/whatsapp/pairing", func(c *gin.Context) {
		c.JSON(http.StatusOK, pairing.Status())
	})
	router.GET("/v1/whatsapp/pairing/qr", func(c *gin.Context) {
		code, err := pairing.QR()
		if err != nil {
			c.JSON(http.StatusConflict, gin.H{"error": "qr_unavailable"})
			return
		}
		png, err := qrcode.Encode(code, qrcode.Medium, 512)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "qr_generation_failed"})
			return
		}
		c.Data(http.StatusOK, "image/png", png)
	})
	return router
}

func protectAPI(keys config.APIKeys) gin.HandlerFunc {
	owner := sha256.Sum256([]byte(keys.Owner))
	syncKey := sha256.Sum256([]byte(keys.Sync))
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		if path != "/v1" && !strings.HasPrefix(path, "/v1/") {
			c.Next()
			return
		}
		c.Header("Cache-Control", "no-store")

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
		isOwner := subtle.ConstantTimeCompare(actual[:], owner[:]) == 1
		isSync := subtle.ConstantTimeCompare(actual[:], syncKey[:]) == 1
		if !isOwner && !isSync {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		if !isOwner && (c.Request.Method != http.MethodGet || path != "/v1/sync/changes") {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "forbidden"})
			return
		}
		c.Next()
	}
}
