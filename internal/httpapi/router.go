package httpapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/skip2/go-qrcode"
	"go.mau.fi/whatsmeow/types"

	"lacak/internal/config"
	"lacak/internal/repository"
	"lacak/internal/whatsapp"
)

type pairingService interface {
	Start() error
	Status() whatsapp.Status
	QR() (string, error)
	Groups(context.Context) ([]whatsapp.Group, error)
	Unregister(func(context.Context) error) error
}

type groupStore interface {
	List(context.Context) ([]string, error)
	Add(context.Context, string) error
	Remove(context.Context, string) error
	Clear(context.Context) error
}

type messageStore interface {
	List(context.Context, int64, int) ([]repository.Message, int64, bool, error)
	ListPhotos(context.Context, int64, int) ([]repository.Photo, int64, bool, error)
	PhotoContent(context.Context, string) ([]byte, string, error)
}

func NewRouter(keys config.APIKeys, pairing pairingService, groups groupStore, messages messageStore) http.Handler {
	router := gin.New()
	var groupChanges sync.Mutex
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
	router.DELETE("/v1/whatsapp/session", func(c *gin.Context) {
		groupChanges.Lock()
		defer groupChanges.Unlock()
		err := pairing.Unregister(groups.Clear)
		switch {
		case err == nil:
			c.JSON(http.StatusOK, gin.H{"status": "unregistered", "restart_required": true})
		case errors.Is(err, whatsapp.ErrNotConnected):
			c.JSON(http.StatusConflict, gin.H{"error": "whatsapp_not_connected"})
		case errors.Is(err, whatsapp.ErrRestartRequired), errors.Is(err, whatsapp.ErrUnregistering):
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		case errors.Is(err, whatsapp.ErrClearGroups):
			c.JSON(http.StatusInternalServerError, gin.H{"error": "group_clear_failed", "unregister_attempted": false})
		default:
			c.JSON(http.StatusBadGateway, gin.H{"error": "unregister_outcome_unknown", "groups_cleared": true, "restart_required": true})
		}
	})
	router.GET("/v1/whatsapp/groups", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
		defer cancel()
		result, err := pairing.Groups(ctx)
		if err != nil {
			groupProviderError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"groups": result})
	})
	router.GET("/v1/whatsapp/groups/selected", func(c *gin.Context) {
		result, err := groups.List(c.Request.Context())
		if err != nil {
			groupStoreError(c)
			return
		}
		c.JSON(http.StatusOK, gin.H{"group_ids": result})
	})
	listMessages := func(c *gin.Context) {
		after := int64(0)
		limit := 50
		query := c.Request.URL.Query()
		if values, ok := query["after"]; ok {
			if len(values) != 1 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_after"})
				return
			}
			var err error
			after, err = strconv.ParseInt(values[0], 10, 64)
			if err != nil || after < 0 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_after"})
				return
			}
		}
		if values, ok := query["limit"]; ok {
			if len(values) != 1 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_limit"})
				return
			}
			var err error
			limit, err = strconv.Atoi(values[0])
			if err != nil || limit < 1 || limit > 100 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_limit"})
				return
			}
		}
		result, next, hasMore, err := messages.List(c.Request.Context(), after, limit)
		if err != nil {
			log.Print("source message database operation failed")
			c.JSON(http.StatusInternalServerError, gin.H{"error": "message_storage_failed"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"messages": result, "next_cursor": strconv.FormatInt(next, 10), "has_more": hasMore})
	}
	router.GET("/v1/whatsapp/messages", listMessages)
	router.GET("/v1/sync/messages", listMessages)
	router.GET("/v1/sync/photos", func(c *gin.Context) {
		values := c.Request.URL.Query()
		if len(values["after"]) > 1 || len(values["limit"]) > 1 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_pagination"})
			return
		}
		after := int64(0)
		limit := 50
		var err error
		if values.Has("after") {
			after, err = strconv.ParseInt(values.Get("after"), 10, 64)
			if err != nil || after < 0 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_after"})
				return
			}
		}
		if values.Has("limit") {
			limit, err = strconv.Atoi(values.Get("limit"))
			if err != nil || limit < 1 || limit > 100 {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_limit"})
				return
			}
		}
		photos, next, hasMore, err := messages.ListPhotos(c.Request.Context(), after, limit)
		if err != nil {
			log.Print("photo database operation failed")
			c.JSON(http.StatusInternalServerError, gin.H{"error": "photo_storage_failed"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"photos": photos, "next_cursor": strconv.FormatInt(next, 10), "has_more": hasMore})
	})
	router.GET("/v1/sync/photos/:id/content", func(c *gin.Context) {
		id := c.Param("id")
		parsed, err := uuid.Parse(id)
		if err != nil || parsed.String() != id {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_photo_id"})
			return
		}
		data, mime, err := messages.PhotoContent(c.Request.Context(), id)
		if errors.Is(err, sql.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "photo_not_found"})
			return
		}
		if err != nil {
			log.Print("photo database operation failed")
			c.JSON(http.StatusInternalServerError, gin.H{"error": "photo_storage_failed"})
			return
		}
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(http.StatusOK, mime, data)
	})
	router.POST("/v1/whatsapp/groups/selected", func(c *gin.Context) {
		groupChanges.Lock()
		defer groupChanges.Unlock()
		var input struct {
			GroupID string `json:"group_id"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil || !validGroupID(input.GroupID) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_group_id"})
			return
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
		defer cancel()
		joined, err := pairing.Groups(ctx)
		if err != nil {
			groupProviderError(c, err)
			return
		}
		found := false
		for _, group := range joined {
			if group.ID == input.GroupID {
				found = true
				break
			}
		}
		if !found {
			c.JSON(http.StatusNotFound, gin.H{"error": "group_not_joined"})
			return
		}
		if err := groups.Add(c.Request.Context(), input.GroupID); err != nil {
			groupStoreError(c)
			return
		}
		c.JSON(http.StatusOK, gin.H{"group_id": input.GroupID, "selected": true})
	})
	router.DELETE("/v1/whatsapp/groups/selected/:id", func(c *gin.Context) {
		id := c.Param("id")
		if !validGroupID(id) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_group_id"})
			return
		}
		if err := groups.Remove(c.Request.Context(), id); err != nil {
			groupStoreError(c)
			return
		}
		c.Status(http.StatusNoContent)
	})
	return router
}

func validGroupID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	jid, err := types.ParseJID(id)
	if err != nil || jid.Server != types.GroupServer || jid.User == "" || jid.String() != id || jid.RawAgent != 0 || jid.Device != 0 || jid.Integrator != 0 {
		return false
	}
	for _, char := range jid.User {
		if (char < '0' || char > '9') && char != '-' {
			return false
		}
	}
	return true
}

func groupProviderError(c *gin.Context, err error) {
	if errors.Is(err, whatsapp.ErrNotConnected) {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "whatsapp_not_connected"})
		return
	}
	log.Print("WhatsApp group list failed")
	c.JSON(http.StatusBadGateway, gin.H{"error": "whatsapp_groups_unavailable"})
}

func groupStoreError(c *gin.Context) {
	log.Print("selected group database operation failed")
	c.JSON(http.StatusInternalServerError, gin.H{"error": "group_storage_failed"})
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
		photoContent := strings.HasPrefix(path, "/v1/sync/photos/") && strings.HasSuffix(path, "/content") && strings.Count(path, "/") == 5
		if !isOwner && (c.Request.Method != http.MethodGet || (path != "/v1/sync/changes" && path != "/v1/sync/messages" && path != "/v1/sync/photos" && !photoContent)) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "forbidden"})
			return
		}
		c.Next()
	}
}
