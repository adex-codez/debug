package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"backend/internal/config"
	"github.com/gin-gonic/gin"
)

type memoryStore struct {
	state     string
	provider  Provider
	redirect  string
	challenge string
	consumed  bool
	profile   Profile
	tokens    Tokens
}

func (s *memoryStore) CreateState(_ context.Context, state string, provider Provider, redirect, challenge string, _ time.Time) error {
	s.state, s.provider, s.redirect, s.challenge = state, provider, redirect, challenge
	return nil
}
func (s *memoryStore) ConsumeState(_ context.Context, hash []byte, provider Provider, redirect, verifier string, _ time.Time) error {
	if s.consumed || subtleHash(hash) != subtleHash(hashToken(s.state)) || provider != s.provider || redirect != s.redirect {
		return errInvalidState
	}
	expected, _ := base64.RawURLEncoding.DecodeString(s.challenge)
	actual := sha256.Sum256([]byte(verifier))
	if string(expected) != string(actual[:]) {
		return errInvalidState
	}
	s.consumed = true
	return nil
}
func (s *memoryStore) Complete(_ context.Context, profile Profile, _ Provider, _ time.Time) (Tokens, error) {
	s.profile = profile
	return s.tokens, nil
}
func (s *memoryStore) Refresh(context.Context, string, time.Time) (Tokens, error) {
	return s.tokens, nil
}
func (s *memoryStore) Revoke(context.Context, string) error                 { return nil }
func (s *memoryStore) CurrentUser(context.Context, string) (Profile, error) { return s.profile, nil }

var errInvalidState = &stateError{}

type stateError struct{}

func (*stateError) Error() string { return "invalid state" }

func subtleHash(value []byte) string { return base64.RawStdEncoding.EncodeToString(value) }

func TestAuthorizeReturnsProviderURLAndState(t *testing.T) {
	store := &memoryStore{}
	service := New(store, config.OAuthConfig{Google: config.OAuthProviderConfig{ClientID: "google-client", AuthorizationURL: "https://accounts.example/authorize", TokenURL: "https://accounts.example/token", UserURL: "https://accounts.example/user"}, RedirectURIs: []string{"chrome-extension://test/oauth-callback.html"}})
	router := gin.New()
	service.Register(router.Group("/"))
	request := httptest.NewRequest(http.MethodPost, "/oauth/authorize", jsonBody(map[string]string{"provider": "google", "pkce_challenge": strings.Repeat("a", 43), "redirect_uri": "chrome-extension://test/oauth-callback.html"}))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	var response struct {
		URL   string `json:"authorization_url"`
		State string `json:"state"`
	}
	decode(t, recorder, &response)
	parsed, err := url.Parse(response.URL)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Query().Get("prompt") != "select_account" {
		t.Fatalf("prompt = %q", parsed.Query().Get("prompt"))
	}
	if response.State == "" || store.state != response.State {
		t.Fatal("authorization state was not persisted")
	}
}

func TestAuthorizeRejectsUnknownRedirect(t *testing.T) {
	service := New(&memoryStore{}, config.OAuthConfig{Google: config.OAuthProviderConfig{ClientID: "client"}, RedirectURIs: []string{"chrome-extension://allowed/oauth-callback.html"}})
	router := gin.New()
	service.Register(router.Group("/"))
	request := httptest.NewRequest(http.MethodPost, "/oauth/authorize", jsonBody(map[string]string{"provider": "google", "pkce_challenge": "challenge", "redirect_uri": "chrome-extension://other/oauth-callback.html"}))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
}

func TestCallbackCreatesSessionFromVerifiedGoogleProfile(t *testing.T) {
	verifier := "verifier-value"
	digest := sha256.Sum256([]byte(verifier))
	provider := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/token" {
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(`{"access_token":"provider-token"}`))
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"sub":"google-subject","email":"person@example.com","email_verified":true,"name":"Person","picture":"https://example/avatar"}`))
	}))
	defer provider.Close()
	store := &memoryStore{state: "state-value", provider: Google, redirect: "chrome-extension://test/oauth-callback.html", challenge: base64.RawURLEncoding.EncodeToString(digest[:]), tokens: Tokens{AccessToken: "access", RefreshToken: "refresh"}}
	service := New(store, config.OAuthConfig{Google: config.OAuthProviderConfig{ClientID: "client", ClientSecret: "secret", AuthorizationURL: provider.URL + "/authorize", TokenURL: provider.URL + "/token", UserURL: provider.URL + "/user"}, RedirectURIs: []string{store.redirect}})
	router := gin.New()
	service.Register(router.Group("/"))
	request := httptest.NewRequest(http.MethodPost, "/oauth/callback", jsonBody(map[string]string{"provider": "google", "code": "code", "state": store.state, "pkce_verifier": verifier, "redirect_uri": store.redirect}))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if store.profile.Subject != "google-subject" || !store.consumed {
		t.Fatalf("profile = %+v, consumed = %v", store.profile, store.consumed)
	}
}

func jsonBody(value any) *strings.Reader {
	encoded, _ := json.Marshal(value)
	return strings.NewReader(string(encoded))
}
func decode(t *testing.T, recorder *httptest.ResponseRecorder, target any) {
	t.Helper()
	if err := json.NewDecoder(recorder.Body).Decode(target); err != nil {
		t.Fatal(err)
	}
}
