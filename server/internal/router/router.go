package router

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"backend/internal/auth"
	"backend/internal/config"
	"backend/internal/handler"
	"backend/internal/middleware"
	"backend/internal/screenshot"
	"backend/internal/storage"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

type pinger interface {
	Ping(context.Context) error
}

func New(db pinger, cfg config.Config, authStore auth.Store, dbPool *pgxpool.Pool, storage storage.Storage) (*gin.Engine, error) {
	gin.SetMode(cfg.Server.Mode)

	router := gin.New()
	if err := router.SetTrustedProxies(nil); err != nil {
		return nil, err
	}
	router.Use(middleware.Recovery(), middleware.Logger())
	router.Use(correlationID)
	router.Use(cors(cfg.OAuth.RedirectURIs))
	router.Use(requestGuards(cfg.Server.Mode))

	health := handler.NewHealthHandler(db)
	router.GET("/health", health.Live)
	router.GET("/ready", health.Ready)
	auth.New(authStore, cfg.OAuth).Register(router.Group("/api"))

	// Register screenshot endpoint with auth middleware
	screenshotStore := screenshot.NewPGStore(dbPool)
	screenshotHandler := screenshot.NewHandler(screenshotStore, storage, cfg.Screenshot)
	screenshotGroup := router.Group("/api")
	screenshotGroup.Use(middleware.Auth(authStore))
	screenshotHandler.Register(screenshotGroup)

	return router, nil
}

func correlationID(c *gin.Context) {
	value := make([]byte, 8)
	if _, err := rand.Read(value); err == nil {
		c.Header("X-Correlation-ID", hex.EncodeToString(value))
	}
	c.Next()
}

func requestGuards(mode string) gin.HandlerFunc {
	var mu sync.Mutex
	requests := make(map[string][]time.Time)
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodPost && strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32*1024)
			if mode == "release" && c.Request.TLS == nil {
				c.AbortWithStatusJSON(http.StatusUpgradeRequired, gin.H{"error": "secure connection required"})
				return
			}
			key := c.ClientIP()
			now := time.Now()
			mu.Lock()
			cutoff := now.Add(-time.Minute)
			recent := requests[key][:0]
			for _, requestTime := range requests[key] {
				if requestTime.After(cutoff) {
					recent = append(recent, requestTime)
				}
			}
			if len(recent) >= 60 {
				mu.Unlock()
				c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "too many requests"})
				return
			}
			requests[key] = append(recent, now)
			mu.Unlock()
		}
		c.Next()
	}
}

func cors(allowed []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		for _, value := range allowed {
			parsed, err := url.Parse(value)
			if err == nil && origin != "" && parsed.Scheme+"://"+parsed.Host == origin {
				c.Header("Access-Control-Allow-Origin", origin)
				c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization")
				c.Header("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
				if c.Request.Method == http.MethodOptions {
					c.AbortWithStatus(http.StatusNoContent)
					return
				}
				break
			}
		}
		c.Next()
	}
}
