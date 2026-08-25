package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Server    ServerConfig
	Database  DatabaseConfig
	OAuth     OAuthConfig
	R2        R2Config
	Screenshot ScreenshotConfig
}

type R2Config struct {
	AccountID      string
	AccessKeyID    string
	SecretAccessKey string
	BucketName     string
}

type ScreenshotConfig struct {
	SignedURLExpiry time.Duration
	MaxFileSize     int64
}

type ServerConfig struct {
	Host            string
	Port            int
	Mode            string
	StartupTimeout  time.Duration
	ShutdownTimeout time.Duration
}

type DatabaseConfig struct {
	URL string
}

type OAuthConfig struct {
	Google            OAuthProviderConfig
	GitHub            OAuthProviderConfig
	RedirectURIs      []string
	APIOrigin         string
	GoogleRedirectURI string
	GitHubRedirectURI string
}

type OAuthProviderConfig struct {
	ClientID         string
	ClientSecret     string
	AuthorizationURL string
	TokenURL         string
	UserURL          string
	EmailURL         string
	IssuerURL        string
}

const (
	DefaultStartupTimeout  = 10 * time.Second
	DefaultShutdownTimeout = 10 * time.Second
)

func Load() (Config, error) {
	_ = godotenv.Load()

	port := 8080
	if value := os.Getenv("PORT"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 65535 {
			return Config{}, fmt.Errorf("invalid PORT %q", value)
		}
		port = parsed
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}

	host := os.Getenv("HOST")
	if host == "" {
		host = "0.0.0.0"
	}

	mode := os.Getenv("GIN_MODE")
	if mode == "" {
		mode = "debug"
	}
	if mode != "debug" && mode != "release" && mode != "test" {
		return Config{}, fmt.Errorf("invalid GIN_MODE %q", mode)
	}
	redirectURIs := splitCSV(os.Getenv("OAUTH_REDIRECT_URIS"))
	apiOrigin := os.Getenv("API_ORIGIN")
	if apiOrigin == "" {
		apiOrigin = fmt.Sprintf("http://localhost:%d", port)
	}

	signedURLExpiry := 1 * time.Hour
	if value := os.Getenv("R2_SIGNED_URL_EXPIRY"); value != "" {
		if parsed, err := time.ParseDuration(value); err == nil {
			signedURLExpiry = parsed
		}
	}

	maxFileSize := int64(10 * 1024 * 1024) // 10MB default
	if value := os.Getenv("SCREENSHOT_MAX_FILE_SIZE"); value != "" {
		if parsed, err := strconv.ParseInt(value, 10, 64); err == nil && parsed > 0 {
			maxFileSize = parsed
		}
	}

	return Config{
		Server: ServerConfig{
			Host:            host,
			Port:            port,
			Mode:            mode,
			StartupTimeout:  DefaultStartupTimeout,
			ShutdownTimeout: DefaultShutdownTimeout,
		},
		Database: DatabaseConfig{URL: databaseURL},
		OAuth: OAuthConfig{
			Google:            OAuthProviderConfig{ClientID: os.Getenv("GOOGLE_CLIENT_ID"), ClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"), AuthorizationURL: envOr("GOOGLE_AUTHORIZATION_URL", "https://accounts.google.com/o/oauth2/v2/auth"), TokenURL: envOr("GOOGLE_TOKEN_URL", "https://oauth2.googleapis.com/token"), UserURL: envOr("GOOGLE_USER_URL", "https://openidconnect.googleapis.com/v1/userinfo"), IssuerURL: envOr("GOOGLE_ISSUER_URL", "https://accounts.google.com")},
			GitHub:            OAuthProviderConfig{ClientID: os.Getenv("GITHUB_CLIENT_ID"), ClientSecret: os.Getenv("GITHUB_CLIENT_SECRET"), AuthorizationURL: envOr("GITHUB_AUTHORIZATION_URL", "https://github.com/login/oauth/authorize"), TokenURL: envOr("GITHUB_TOKEN_URL", "https://github.com/login/oauth/access_token"), UserURL: envOr("GITHUB_USER_URL", "https://api.github.com/user"), EmailURL: envOr("GITHUB_EMAIL_URL", "https://api.github.com/user/emails")},
			RedirectURIs:      redirectURIs,
			APIOrigin:         apiOrigin,
			GoogleRedirectURI: envOr("GOOGLE_REDIRECT_URI", apiOrigin+"/api/oauth/google/callback"),
			GitHubRedirectURI: envOr("GITHUB_REDIRECT_URI", apiOrigin+"/api/oauth/github/callback"),
		},
		R2: R2Config{
			AccountID:      os.Getenv("R2_ACCOUNT_ID"),
			AccessKeyID:    os.Getenv("R2_ACCESS_KEY_ID"),
			SecretAccessKey: os.Getenv("R2_SECRET_ACCESS_KEY"),
			BucketName:     os.Getenv("R2_BUCKET_NAME"),
		},
		Screenshot: ScreenshotConfig{
			SignedURLExpiry: signedURLExpiry,
			MaxFileSize:     maxFileSize,
		},
	}, nil
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func splitCSV(value string) []string {
	var result []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			result = append(result, item)
		}
	}
	return result
}

func (c ServerConfig) Address() string {
	return fmt.Sprintf("%s:%d", c.Host, c.Port)
}
