package screenshot

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"backend/internal/config"
	"backend/internal/handler"
	"backend/internal/middleware"
	"backend/internal/storage"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	maxFileSize       = 10 * 1024 * 1024 // 10MB default
	signedURLExpiry   = 1 * time.Hour
	allowedImageTypes = "image/png,image/jpeg"
)

type Store interface {
	InsertScreenshot(ctx context.Context, id, userID, url, title, storageKey, contentType string, fileSize int, createdAt time.Time) error
}

type PGStore struct {
	db *pgxpool.Pool
}

func NewPGStore(db *pgxpool.Pool) *PGStore {
	return &PGStore{db: db}
}

func (s *PGStore) InsertScreenshot(ctx context.Context, id, userID, url, title, storageKey, contentType string, fileSize int, createdAt time.Time) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO screenshots (id, user_id, url, title, storage_key, content_type, file_size, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, userID, url, title, storageKey, contentType, fileSize, createdAt,
	)
	return err
}

type Handler struct {
	store   Store
	storage storage.Storage
	cfg     config.ScreenshotConfig
}

func NewHandler(store Store, storage storage.Storage, cfg config.ScreenshotConfig) *Handler {
	return &Handler{store: store, storage: storage, cfg: cfg}
}

func (h *Handler) Register(router *gin.RouterGroup) {
	router.POST("/screenshots", h.create)
}

func (h *Handler) create(c *gin.Context) {
	userID := c.GetString(middleware.UserIDKey)
	if userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid session"})
		return
	}

	// Parse multipart form
	file, header, err := c.Request.FormFile("image")
	if err != nil {
		slog.InfoContext(c.Request.Context(), "screenshot upload",
			"correlation_id", c.GetHeader("X-Correlation-ID"),
			"operation", "create",
			"outcome", "missing_image",
		)
		c.JSON(http.StatusBadRequest, gin.H{"error": "image file is required"})
		return
	}
	defer file.Close()

	// Validate content type
	contentType := header.Header.Get("Content-Type")
	if !isAllowedImageType(contentType) {
		slog.InfoContext(c.Request.Context(), "screenshot upload",
			"correlation_id", c.GetHeader("X-Correlation-ID"),
			"operation", "create",
			"outcome", "invalid_content_type",
			"content_type", contentType,
		)
		c.JSON(http.StatusBadRequest, gin.H{"error": "only PNG and JPEG images are allowed"})
		return
	}

	// Read file into buffer to check size
	buf := new(bytes.Buffer)
	if _, err := io.Copy(buf, file); err != nil {
		slog.InfoContext(c.Request.Context(), "screenshot upload",
			"correlation_id", c.GetHeader("X-Correlation-ID"),
			"operation", "create",
			"outcome", "read_failed",
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read image"})
		return
	}

	// Validate file size
	maxSize := h.cfg.MaxFileSize
	if maxSize == 0 {
		maxSize = maxFileSize
	}
	if int64(buf.Len()) > maxSize {
		slog.InfoContext(c.Request.Context(), "screenshot upload",
			"correlation_id", c.GetHeader("X-Correlation-ID"),
			"operation", "create",
			"outcome", "file_too_large",
			"file_size", buf.Len(),
			"max_size", maxSize,
		)
		c.JSON(http.StatusBadRequest, gin.H{"error": "file size exceeds maximum allowed"})
		return
	}

	// Get page metadata
	pageURL := c.PostForm("url")
	pageTitle := c.PostForm("title")

	// Generate unique key
	id := uuid.New().String()
	storageKey := fmt.Sprintf("screenshots/%s/%s.png", userID, id)

	// Upload to R2
	if err := h.storage.Upload(c.Request.Context(), storageKey, bytes.NewReader(buf.Bytes()), contentType); err != nil {
		slog.InfoContext(c.Request.Context(), "screenshot upload",
			"correlation_id", c.GetHeader("X-Correlation-ID"),
			"operation", "create",
			"outcome", "storage_upload_failed",
			"error", err.Error(),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to store screenshot"})
		return
	}

	// Store metadata in database
	now := time.Now()
	if err := h.store.InsertScreenshot(c.Request.Context(), id, userID, pageURL, pageTitle, storageKey, contentType, buf.Len(), now); err != nil {
		slog.InfoContext(c.Request.Context(), "screenshot upload",
			"correlation_id", c.GetHeader("X-Correlation-ID"),
			"operation", "create",
			"outcome", "database_insert_failed",
			"error", err.Error(),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save screenshot metadata"})
		return
	}

	// Generate signed URL
	expiry := h.cfg.SignedURLExpiry
	if expiry == 0 {
		expiry = signedURLExpiry
	}
	signedURL, err := h.storage.GenerateSignedURL(c.Request.Context(), storageKey, expiry)
	if err != nil {
		slog.InfoContext(c.Request.Context(), "screenshot upload",
			"correlation_id", c.GetHeader("X-Correlation-ID"),
			"operation", "create",
			"outcome", "signed_url_failed",
			"error", err.Error(),
		)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate signed URL"})
		return
	}

	slog.InfoContext(c.Request.Context(), "screenshot upload",
		"correlation_id", c.GetHeader("X-Correlation-ID"),
		"operation", "create",
		"outcome", "success",
		"user_id", userID,
		"storage_key", storageKey,
		"file_size", buf.Len(),
	)

	handler.Success(c, gin.H{
		"id":        id,
		"signedUrl": signedURL,
		"createdAt": now,
	})
}

func isAllowedImageType(contentType string) bool {
	allowed := strings.Split(allowedImageTypes, ",")
	for _, t := range allowed {
		if strings.TrimSpace(t) == contentType {
			return true
		}
	}
	return false
}
