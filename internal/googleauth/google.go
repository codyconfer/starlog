// Package googleauth provides refreshable Google OAuth credentials.
package googleauth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const tokenEndpoint = "https://oauth2.googleapis.com/token"

// Credentials are stored as a single OS-keychain value, never in Starlog config.
type Credentials struct {
	ClientID     string    `json:"client_id"`
	ClientSecret string    `json:"client_secret"`
	RefreshToken string    `json:"refresh_token"`
	AccessToken  string    `json:"access_token"`
	Expiry       time.Time `json:"expiry"`
}

// Source provides the bearer token for a Google API request.
type Source interface {
	Token(context.Context) (string, error)
}

type staticSource string

func (s staticSource) Token(context.Context) (string, error) {
	if strings.TrimSpace(string(s)) == "" {
		return "", fmt.Errorf("Google OAuth access token is required")
	}
	return string(s), nil
}

// StaticSource adapts a manually supplied access token to Source.
func StaticSource(token string) Source { return staticSource(token) }

// TokenSource refreshes OAuth access tokens as they approach expiration.
type TokenSource struct {
	mu          sync.Mutex
	credentials Credentials
	client      *http.Client
	tokenURL    string
}

func NewTokenSource(credentials Credentials) (*TokenSource, error) {
	if credentials.AccessToken == "" && (credentials.ClientID == "" || credentials.ClientSecret == "" || credentials.RefreshToken == "") {
		return nil, fmt.Errorf("Google OAuth credentials are incomplete")
	}
	return &TokenSource{credentials: credentials, client: &http.Client{Timeout: 15 * time.Second}, tokenURL: tokenEndpoint}, nil
}

func (s *TokenSource) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.credentials.AccessToken != "" && time.Until(s.credentials.Expiry) > time.Minute {
		return s.credentials.AccessToken, nil
	}
	if s.credentials.RefreshToken == "" {
		if s.credentials.AccessToken != "" {
			return s.credentials.AccessToken, nil
		}
		return "", fmt.Errorf("Google OAuth refresh token is missing; reconnect with `starlog connect`")
	}
	form := url.Values{
		"client_id":     {s.credentials.ClientID},
		"client_secret": {s.credentials.ClientSecret},
		"refresh_token": {s.credentials.RefreshToken},
		"grant_type":    {"refresh_token"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("refresh Google OAuth token: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var result struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Error       string `json:"error"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(&result); err != nil {
		return "", fmt.Errorf("decode Google OAuth refresh response: %w", err)
	}
	if resp.StatusCode != http.StatusOK || result.AccessToken == "" {
		return "", fmt.Errorf("Google OAuth token refresh failed: %s", result.Error)
	}
	s.credentials.AccessToken = result.AccessToken
	s.credentials.Expiry = time.Now().Add(time.Duration(result.ExpiresIn) * time.Second)
	return result.AccessToken, nil
}

// DecodeCredentials decodes the keychain value written by the connect command.
func DecodeCredentials(data []byte) (Credentials, error) {
	var credentials Credentials
	if err := json.Unmarshal(data, &credentials); err != nil {
		return Credentials{}, fmt.Errorf("decode Google OAuth credentials: %w", err)
	}
	return credentials, nil
}

// Encode serializes credentials for storage in the OS keychain.
func (c Credentials) Encode() ([]byte, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return nil, fmt.Errorf("encode Google OAuth credentials: %w", err)
	}
	return data, nil
}
