package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"backend/internal/config"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const attemptLifetime = 10 * time.Minute

var pkcePattern = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

type Provider string

const (
	Google Provider = "google"
	GitHub Provider = "github"
)

type Profile struct {
	Provider      Provider `json:"provider"`
	Subject       string   `json:"subject"`
	Email         string   `json:"email"`
	EmailVerified bool     `json:"email_verified"`
	Name          string   `json:"display_name"`
	Avatar        string   `json:"avatar_url"`
}

type Tokens struct {
	AccessToken      string    `json:"accessToken"`
	RefreshToken     string    `json:"refreshToken"`
	AccessExpiresAt  time.Time `json:"accessExpiresAt"`
	RefreshExpiresAt time.Time `json:"refreshExpiresAt"`
}

type Store interface {
	CreateState(context.Context, string, Provider, string, string, string, time.Time) error
	ResolveStateRedirect(context.Context, []byte, Provider, string, time.Time) (string, error)
	ConsumeState(context.Context, []byte, Provider, string, string, string, time.Time) error
	Complete(context.Context, Profile, Provider, time.Time) (Tokens, error)
	Refresh(context.Context, string, time.Time) (Tokens, error)
	Revoke(context.Context, string) error
	CurrentUser(context.Context, string) (Profile, error)
	UserID(ctx context.Context, token string) (string, error)
}

type Service struct {
	store                Store
	providers            map[Provider]config.OAuthProviderConfig
	redirectURIs         map[string]bool
	providerRedirectURIs map[Provider]string
}

func New(store Store, cfg config.OAuthConfig) *Service {
	redirects := make(map[string]bool, len(cfg.RedirectURIs))
	for _, redirect := range cfg.RedirectURIs {
		redirects[redirect] = true
	}
	return &Service{
		store: store,
		providers: map[Provider]config.OAuthProviderConfig{
			Google: cfg.Google,
			GitHub: cfg.GitHub,
		},
		redirectURIs:         redirects,
		providerRedirectURIs: map[Provider]string{Google: cfg.GoogleRedirectURI, GitHub: cfg.GitHubRedirectURI},
	}
}

func (s *Service) Register(router *gin.RouterGroup) {
	router.POST("/oauth/authorize", s.authorize)
	router.POST("/oauth/callback", s.callback)
	router.GET("/oauth/:provider/callback", s.providerCallback)
	router.POST("/auth/refresh", s.refresh)
	router.POST("/auth/logout", s.logout)
	router.GET("/auth/me", s.me)
}

type authorizeRequest struct {
	Provider      Provider `json:"provider" binding:"required"`
	PKCEChallenge string   `json:"pkce_challenge" binding:"required"`
	RedirectURI   string   `json:"redirect_uri" binding:"required"`
}

type callbackRequest struct {
	Provider     Provider `json:"provider" binding:"required"`
	Code         string   `json:"code" binding:"required"`
	State        string   `json:"state" binding:"required"`
	PKCEVerifier string   `json:"pkce_verifier" binding:"required"`
	RedirectURI  string   `json:"redirect_uri" binding:"required"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required"`
}

func (s *Service) authorize(c *gin.Context) {
	providerName := "unknown"
	outcome := "failure"
	defer func() { logOutcome(c, providerName, "authorization_url", outcome) }()
	var request authorizeRequest
	if c.ShouldBindJSON(&request) != nil {
		outcome = "invalid_request"
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid authorization request"})
		return
	}
	providerName = string(request.Provider)
	redirectAllowed := s.redirectURIs[request.RedirectURI]
	provider := s.providers[request.Provider]
	providerConfigured := provider.ClientID != "" && provider.AuthorizationURL != "" && provider.TokenURL != "" && provider.UserURL != ""
	pkceValid := pkcePattern.MatchString(request.PKCEChallenge)
	if request.Provider != Google && request.Provider != GitHub {
		outcome = "unknown_provider"
	} else if !redirectAllowed {
		outcome = "redirect_not_allowed"
	} else if !providerConfigured {
		outcome = "provider_not_configured"
	} else if !pkceValid {
		outcome = "invalid_pkce_challenge"
	}
	if outcome != "failure" {
		slog.InfoContext(c.Request.Context(), "oauth authorization request rejected",
			"provider", providerName,
			"redirect_uri", request.RedirectURI,
			"redirect_allowed", redirectAllowed,
			"provider_configured", providerConfigured,
			"pkce_valid", pkceValid,
			"outcome", outcome,
		)
		outcome = "invalid_request"
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid authorization request"})
		return
	}
	providerRedirect := s.providerRedirect(request.Provider)
	if providerRedirect == "" {
		outcome = "missing_provider_redirect"
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid authorization request"})
		return
	}
	state, err := randomString(32)
	if err != nil || s.store.CreateState(c, state, request.Provider, request.RedirectURI, providerRedirect, request.PKCEChallenge, time.Now()) != nil {
		outcome = "state_creation_failed"
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not start sign-in"})
		return
	}
	values := url.Values{
		"client_id":             {provider.ClientID},
		"redirect_uri":          {providerRedirect},
		"response_type":         {"code"},
		"state":                 {state},
		"code_challenge":        {request.PKCEChallenge},
		"code_challenge_method": {"S256"},
	}
	if request.Provider == Google {
		values.Set("scope", "openid email profile")
		values.Set("prompt", "select_account")
	} else {
		values.Set("scope", "read:user user:email")
	}
	outcome = "success"
	c.JSON(http.StatusOK, gin.H{"authorization_url": provider.AuthorizationURL + "?" + values.Encode(), "state": state})
}

func (s *Service) providerCallback(c *gin.Context) {
	outcome := "failure"
	provider := Provider(c.Param("provider"))
	defer func() { logOutcome(c, string(provider), "provider_callback", outcome) }()
	if provider != Google && provider != GitHub {
		outcome = "unknown_provider"
		c.Status(http.StatusNotFound)
		return
	}
	state := c.Query("state")
	if state == "" {
		outcome = "missing_state"
		c.Status(http.StatusBadRequest)
		return
	}
	redirect, err := s.store.ResolveStateRedirect(c, hashToken(state), provider, s.providerRedirect(provider), time.Now())
	if err != nil || !s.redirectURIs[redirect] {
		outcome = "invalid_state"
		c.Status(http.StatusBadRequest)
		return
	}
	query := url.Values{"state": {state}}
	if code := c.Query("code"); code != "" {
		query.Set("code", code)
	} else if providerError := c.Query("error"); providerError != "" {
		query.Set("error", providerError)
	} else {
		outcome = "missing_provider_result"
		c.Status(http.StatusBadRequest)
		return
	}
	outcome = "success"
	c.Redirect(http.StatusFound, redirect+"?"+query.Encode())
}

func (s *Service) callback(c *gin.Context) {
	providerName := "unknown"
	outcome := "failure"
	defer func() { logOutcome(c, providerName, "callback", outcome) }()
	var request callbackRequest
	if c.ShouldBindJSON(&request) != nil {
		outcome = "invalid_request"
		c.JSON(http.StatusBadRequest, gin.H{"error": "could not complete sign-in"})
		return
	}
	providerName = string(request.Provider)
	if !s.valid(request.Provider, request.RedirectURI) || s.providerRedirect(request.Provider) == "" {
		outcome = "invalid_redirect"
		c.JSON(http.StatusBadRequest, gin.H{"error": "could not complete sign-in"})
		return
	}
	stateHash := hashToken(request.State)
	providerRedirect := s.providerRedirect(request.Provider)
	if err := s.store.ConsumeState(c, stateHash, request.Provider, request.RedirectURI, providerRedirect, request.PKCEVerifier, time.Now()); err != nil {
		outcome = "invalid_state_or_pkce"
		c.JSON(http.StatusBadRequest, gin.H{"error": "could not complete sign-in"})
		return
	}
	profile, err := s.fetchProfile(c, request.Provider, request.Code, providerRedirect, request.PKCEVerifier)
	if err != nil {
		outcome = errorOutcome(err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "could not complete sign-in"})
		return
	}
	if profile.Subject == "" || profile.Email == "" || !profile.EmailVerified {
		outcome = "incomplete_provider_profile"
		c.JSON(http.StatusBadRequest, gin.H{"error": "could not complete sign-in"})
		return
	}
	tokens, err := s.store.Complete(c, profile, request.Provider, time.Now())
	if err != nil {
		outcome = "session_creation_failed"
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not complete sign-in"})
		return
	}
	outcome = "success"
	c.JSON(http.StatusOK, tokens)
}

func (s *Service) refresh(c *gin.Context) {
	outcome := "failure"
	defer func() { logOutcome(c, "", "refresh", outcome) }()
	var request refreshRequest
	if c.ShouldBindJSON(&request) != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid refresh request"})
		return
	}
	tokens, err := s.store.Refresh(c, request.RefreshToken, time.Now())
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid session"})
		return
	}
	outcome = "success"
	c.JSON(http.StatusOK, tokens)
}

func (s *Service) logout(c *gin.Context) {
	outcome := "success"
	defer func() { logOutcome(c, "", "logout", outcome) }()
	var request refreshRequest
	_ = c.ShouldBindJSON(&request)
	if request.RefreshToken == "" {
		request.RefreshToken = bearer(c)
	}
	if err := s.store.Revoke(c, request.RefreshToken); err != nil {
		outcome = "revocation_failed"
	}
	c.Status(http.StatusNoContent)
}

func (s *Service) me(c *gin.Context) {
	outcome := "failure"
	defer func() { logOutcome(c, "", "current_user", outcome) }()
	profile, err := s.store.CurrentUser(c, bearer(c))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid session"})
		return
	}
	outcome = "success"
	c.JSON(http.StatusOK, profile)
}

func logOutcome(c *gin.Context, provider, operation, outcome string) {
	slog.InfoContext(c.Request.Context(), "authentication outcome",
		"correlation_id", c.GetHeader("X-Correlation-ID"),
		"operation", operation,
		"provider", provider,
		"outcome", outcome,
	)
}

func errorOutcome(err error) string {
	switch err.Error() {
	case "provider token exchange failed":
		return "provider_token_exchange_failed"
	case "provider identity verification failed":
		return "provider_identity_verification_failed"
	case "provider profile request failed":
		return "provider_profile_request_failed"
	case "provider email request failed":
		return "provider_email_request_failed"
	default:
		return "provider_response_invalid"
	}
}

func (s *Service) valid(provider Provider, redirect string) bool {
	configuration, knownProvider := s.providers[provider]
	return knownProvider && configuration.ClientID != "" && configuration.AuthorizationURL != "" && configuration.TokenURL != "" && configuration.UserURL != "" && s.redirectURIs[redirect]
}

func (s *Service) providerRedirect(provider Provider) string {
	return s.providerRedirectURIs[provider]
}

func bearer(c *gin.Context) string {
	value := c.GetHeader("Authorization")
	if !strings.HasPrefix(value, "Bearer ") {
		return ""
	}
	return strings.TrimPrefix(value, "Bearer ")
}

func randomString(size int) (string, error) {
	value := make([]byte, size)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func hashToken(value string) []byte {
	hash := sha256.Sum256([]byte(value))
	return hash[:]
}

func (s *Service) fetchProfile(ctx context.Context, provider Provider, code, redirect, verifier string) (Profile, error) {
	configuration := s.providers[provider]
	form := url.Values{
		"client_id":     {configuration.ClientID},
		"client_secret": {configuration.ClientSecret},
		"code":          {code},
		"grant_type":    {"authorization_code"},
		"redirect_uri":  {redirect},
		"code_verifier": {verifier},
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, configuration.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return Profile{}, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return Profile{}, err
	}
	defer response.Body.Close()
	if response.StatusCode >= http.StatusMultipleChoices {
		return Profile{}, errors.New("provider token exchange failed")
	}
	var token struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
	}
	if err := json.NewDecoder(response.Body).Decode(&token); err != nil || token.AccessToken == "" {
		return Profile{}, errors.New("provider token exchange failed")
	}
	if provider == Google && configuration.IssuerURL != "" {
		if token.IDToken == "" {
			return Profile{}, errors.New("provider identity verification failed")
		}
		issuer, err := oidc.NewProvider(ctx, configuration.IssuerURL)
		if err != nil {
			return Profile{}, errors.New("provider identity verification failed")
		}
		claims := struct {
			Subject       string `json:"sub"`
			Email         string `json:"email"`
			Name          string `json:"name"`
			Picture       string `json:"picture"`
			EmailVerified bool   `json:"email_verified"`
		}{}
		verified, err := issuer.Verifier(&oidc.Config{ClientID: configuration.ClientID}).Verify(ctx, token.IDToken)
		if err != nil || verified.Claims(&claims) != nil || claims.Subject == "" || claims.Email == "" || !claims.EmailVerified {
			return Profile{}, errors.New("provider identity verification failed")
		}
		return Profile{Subject: claims.Subject, Email: claims.Email, EmailVerified: true, Name: claims.Name, Avatar: claims.Picture}, nil
	}
	value, err := providerObject(ctx, configuration.UserURL, token.AccessToken)
	if err != nil {
		return Profile{}, err
	}
	if provider == Google {
		email, _ := value["email"].(string)
		verified, _ := value["email_verified"].(bool)
		subject, _ := value["sub"].(string)
		name, _ := value["name"].(string)
		avatar, _ := value["picture"].(string)
		return Profile{Subject: subject, Email: email, EmailVerified: verified, Name: name, Avatar: avatar}, nil
	}
	profile := Profile{Subject: stringValue(value["id"]), Email: stringValue(value["email"]), Name: stringValue(value["name"]), Avatar: stringValue(value["avatar_url"])}
	emails, err := providerArray(ctx, configuration.EmailURL, token.AccessToken)
	if err != nil {
		return Profile{}, err
	}
	for _, item := range emails {
		verified, _ := item["verified"].(bool)
		primary, _ := item["primary"].(bool)
		if verified && (primary || !profile.EmailVerified) {
			profile.Email = stringValue(item["email"])
			profile.EmailVerified = true
			break
		}
	}
	return profile, nil
}

func providerObject(ctx context.Context, endpoint, token string) (map[string]any, error) {
	request, err := providerRequest(ctx, endpoint, token)
	if err != nil {
		return nil, err
	}
	defer request.Body.Close()
	if request.StatusCode >= http.StatusMultipleChoices {
		return nil, errors.New("provider profile request failed")
	}
	var value map[string]any
	return value, json.NewDecoder(request.Body).Decode(&value)
}

func providerArray(ctx context.Context, endpoint, token string) ([]map[string]any, error) {
	request, err := providerRequest(ctx, endpoint, token)
	if err != nil {
		return nil, err
	}
	defer request.Body.Close()
	if request.StatusCode >= http.StatusMultipleChoices {
		return nil, errors.New("provider email request failed")
	}
	var value []map[string]any
	return value, json.NewDecoder(request.Body).Decode(&value)
}

func providerRequest(ctx context.Context, endpoint, token string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Accept", "application/json")
	return http.DefaultClient.Do(request)
}

func stringValue(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case float64:
		return strconv.FormatInt(int64(value), 10)
	default:
		return ""
	}
}

type PGStore struct{ db *pgxpool.Pool }

func NewPGStore(db *pgxpool.Pool) *PGStore { return &PGStore{db: db} }

func (s *PGStore) CreateState(ctx context.Context, state string, provider Provider, redirect, providerRedirect, challenge string, now time.Time) error {
	_, err := s.db.Exec(ctx, `INSERT INTO oauth_states (id,state_hash,provider,redirect_uri,provider_redirect_uri,pkce_challenge,created_at) VALUES ($1,$2,$3,$4,$5,$6,$7)`, uuid.New(), hashToken(state), provider, redirect, providerRedirect, challenge, now)
	return err
}

func (s *PGStore) ResolveStateRedirect(ctx context.Context, hash []byte, provider Provider, providerRedirect string, now time.Time) (string, error) {
	var redirect string
	err := s.db.QueryRow(ctx, `SELECT redirect_uri FROM oauth_states WHERE state_hash=$1 AND provider=$2 AND provider_redirect_uri=$3 AND consumed_at IS NULL AND created_at > $4`, hash, provider, providerRedirect, now.Add(-attemptLifetime)).Scan(&redirect)
	return redirect, err
}

func (s *PGStore) ConsumeState(ctx context.Context, hash []byte, provider Provider, redirect, providerRedirect, verifier string, now time.Time) error {
	var challenge string
	digest := sha256.Sum256([]byte(verifier))
	expectedChallenge := base64.RawURLEncoding.EncodeToString(digest[:])
	err := s.db.QueryRow(ctx, `UPDATE oauth_states SET consumed_at=$1 WHERE state_hash=$2 AND provider=$3 AND redirect_uri=$4 AND provider_redirect_uri=$5 AND pkce_challenge=$6 AND consumed_at IS NULL AND created_at > $7 RETURNING pkce_challenge`, now, hash, provider, redirect, providerRedirect, expectedChallenge, now.Add(-attemptLifetime)).Scan(&challenge)
	if err != nil || challenge == "" {
		return errors.New("invalid oauth state")
	}
	return nil
}

func (s *PGStore) Complete(ctx context.Context, profile Profile, provider Provider, now time.Time) (Tokens, error) {
	transaction, err := s.db.Begin(ctx)
	if err != nil {
		return Tokens{}, err
	}
	defer transaction.Rollback(ctx)
	var userID uuid.UUID
	err = transaction.QueryRow(ctx, `SELECT user_id FROM oauth_identities WHERE provider=$1 AND provider_subject_id=$2`, provider, profile.Subject).Scan(&userID)
	if err == pgx.ErrNoRows {
		userID = uuid.New()
		if _, err = transaction.Exec(ctx, `INSERT INTO users(id) VALUES ($1)`, userID); err == nil {
			_, err = transaction.Exec(ctx, `INSERT INTO oauth_identities(id,user_id,provider,provider_subject_id,email,email_verified,display_name,avatar_url,updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, uuid.New(), userID, provider, profile.Subject, profile.Email, profile.EmailVerified, profile.Name, profile.Avatar, now)
		}
	} else if err == nil {
		_, err = transaction.Exec(ctx, `UPDATE oauth_identities SET email=$1,email_verified=$2,display_name=$3,avatar_url=$4,updated_at=$5 WHERE user_id=$6`, profile.Email, profile.EmailVerified, profile.Name, profile.Avatar, now, userID)
	}
	if err != nil {
		return Tokens{}, err
	}
	sessionID, familyID := uuid.New(), uuid.New()
	if _, err = transaction.Exec(ctx, `INSERT INTO extension_sessions(id,user_id,refresh_family_id,created_at) VALUES ($1,$2,$3,$4)`, sessionID, userID, familyID, now); err != nil {
		return Tokens{}, err
	}
	tokens, refreshHash, err := issueTokens(now)
	if err != nil {
		return Tokens{}, err
	}
	if _, err = transaction.Exec(ctx, `INSERT INTO refresh_tokens(id,session_id,family_id,token_hash,created_at,expires_at) VALUES ($1,$2,$3,$4,$5,$6)`, uuid.New(), sessionID, familyID, refreshHash, now, tokens.RefreshExpiresAt); err != nil {
		return Tokens{}, err
	}
	if _, err = transaction.Exec(ctx, `INSERT INTO access_tokens(token_hash,session_id,expires_at) VALUES ($1,$2,$3)`, hashToken(tokens.AccessToken), sessionID, tokens.AccessExpiresAt); err != nil {
		return Tokens{}, err
	}
	if err = transaction.Commit(ctx); err != nil {
		return Tokens{}, err
	}
	return tokens, nil
}

func (s *PGStore) Refresh(ctx context.Context, token string, now time.Time) (Tokens, error) {
	transaction, err := s.db.Begin(ctx)
	if err != nil {
		return Tokens{}, err
	}
	defer transaction.Rollback(ctx)
	var sessionID, familyID uuid.UUID
	var expires time.Time
	var rotated, revoked *time.Time
	err = transaction.QueryRow(ctx, `SELECT r.session_id,r.family_id,r.expires_at,r.rotated_at,r.revoked_at FROM refresh_tokens r JOIN extension_sessions s ON s.id=r.session_id WHERE r.token_hash=$1 AND s.revoked_at IS NULL FOR UPDATE OF r`, hashToken(token)).Scan(&sessionID, &familyID, &expires, &rotated, &revoked)
	if err != nil || revoked != nil || !expires.After(now) {
		return Tokens{}, errors.New("invalid refresh token")
	}
	if rotated != nil {
		_, _ = transaction.Exec(ctx, `UPDATE refresh_tokens SET revoked_at=$1 WHERE family_id=$2`, now, familyID)
		_, _ = transaction.Exec(ctx, `UPDATE extension_sessions SET revoked_at=$1 WHERE refresh_family_id=$2`, now, familyID)
		_ = transaction.Commit(ctx)
		return Tokens{}, errors.New("refresh token reuse detected")
	}
	tokens, nextHash, err := issueTokens(now)
	if err != nil {
		return Tokens{}, err
	}
	if _, err = transaction.Exec(ctx, `UPDATE refresh_tokens SET rotated_at=$1 WHERE token_hash=$2`, now, hashToken(token)); err != nil {
		return Tokens{}, err
	}
	if _, err = transaction.Exec(ctx, `INSERT INTO refresh_tokens(id,session_id,family_id,token_hash,created_at,expires_at) VALUES ($1,$2,$3,$4,$5,$6)`, uuid.New(), sessionID, familyID, nextHash, now, tokens.RefreshExpiresAt); err != nil {
		return Tokens{}, err
	}
	if _, err = transaction.Exec(ctx, `INSERT INTO access_tokens(token_hash,session_id,expires_at) VALUES ($1,$2,$3)`, hashToken(tokens.AccessToken), sessionID, tokens.AccessExpiresAt); err != nil {
		return Tokens{}, err
	}
	if err = transaction.Commit(ctx); err != nil {
		return Tokens{}, err
	}
	return tokens, nil
}

func (s *PGStore) Revoke(ctx context.Context, token string) error {
	_, err := s.db.Exec(ctx, `UPDATE extension_sessions SET revoked_at=now() WHERE id=(SELECT session_id FROM refresh_tokens WHERE token_hash=$1)`, hashToken(token))
	return err
}

func (s *PGStore) CurrentUser(ctx context.Context, token string) (Profile, error) {
	var profile Profile
	err := s.db.QueryRow(ctx, `SELECT i.provider,i.provider_subject_id,i.email,i.display_name,i.avatar_url,i.email_verified FROM oauth_identities i JOIN extension_sessions s ON s.user_id=i.user_id JOIN access_tokens a ON a.session_id=s.id WHERE a.token_hash=$1 AND a.expires_at>now() AND s.revoked_at IS NULL`, hashToken(token)).Scan(&profile.Provider, &profile.Subject, &profile.Email, &profile.Name, &profile.Avatar, &profile.EmailVerified)
	return profile, err
}

func (s *PGStore) UserID(ctx context.Context, token string) (string, error) {
	var userID string
	err := s.db.QueryRow(ctx, `SELECT s.user_id::text FROM extension_sessions s JOIN access_tokens a ON a.session_id=s.id WHERE a.token_hash=$1 AND a.expires_at>now() AND s.revoked_at IS NULL`, hashToken(token)).Scan(&userID)
	return userID, err
}

func issueTokens(now time.Time) (Tokens, []byte, error) {
	access, err := randomString(32)
	if err != nil {
		return Tokens{}, nil, err
	}
	refresh, err := randomString(48)
	if err != nil {
		return Tokens{}, nil, err
	}
	tokens := Tokens{AccessToken: access, RefreshToken: refresh, AccessExpiresAt: now.Add(15 * time.Minute), RefreshExpiresAt: now.Add(30 * 24 * time.Hour)}
	return tokens, hashToken(refresh), nil
}
