package servers

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const deviceCodeLifetime = 5 * time.Minute

var errRegistrationNotFound = errors.New("registration not found or expired")

// DeviceAuth manages one-time device approval codes and persistent device credentials.
type DeviceAuth struct {
	mu       sync.Mutex
	path     string
	tokens   map[string]string // SHA-256 token hash -> device name
	pending  map[string]*deviceRegistration
	requests chan ApprovalRequest
}

type deviceRegistration struct {
	id        string
	code      string
	secret    string
	name      string
	expiresAt time.Time
	token     string
}

type storedDeviceTokens struct {
	Tokens map[string]string `json:"tokens"`
}

type DeviceRegistration struct {
	RequestID string    `json:"request_id"`
	Code      string    `json:"code"`
	Secret    string    `json:"secret"`
	ExpiresAt time.Time `json:"expires_at"`
}

type ApprovalRequest struct {
	Code      string
	Device    string
	ExpiresAt time.Time
}

// NewDeviceAuth loads device-token hashes from path. The file is created with
// owner-only permissions when the first device is approved.
func NewDeviceAuth(path string) (*DeviceAuth, error) {
	a := &DeviceAuth{path: path, tokens: make(map[string]string), pending: make(map[string]*deviceRegistration), requests: make(chan ApprovalRequest, 64)}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read device credentials: %w", err)
	}
	var stored storedDeviceTokens
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("parse device credentials: %w", err)
	}
	if stored.Tokens != nil {
		a.tokens = stored.Tokens
	}
	return a, nil
}

func randomText(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Request creates a short-lived registration code. The secret binds subsequent
// polling to the client that requested the code.
func (a *DeviceAuth) Request(name string) (DeviceRegistration, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return DeviceRegistration{}, fmt.Errorf("device name must be 1–80 characters")
	}
	codeBytes := make([]byte, 5)
	if _, err := rand.Read(codeBytes); err != nil {
		return DeviceRegistration{}, fmt.Errorf("generate device code: %w", err)
	}
	code := strings.TrimRight(base32.StdEncoding.EncodeToString(codeBytes), "=")
	id, err := randomText(24)
	if err != nil {
		return DeviceRegistration{}, fmt.Errorf("generate registration ID: %w", err)
	}
	secret, err := randomText(32)
	if err != nil {
		return DeviceRegistration{}, fmt.Errorf("generate registration secret: %w", err)
	}
	expires := time.Now().Add(deviceCodeLifetime)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cleanExpiredLocked(time.Now())
	if len(a.pending) >= cap(a.requests) {
		return DeviceRegistration{}, errors.New("too many pending device registrations; try again later")
	}
	for a.pending[code] != nil {
		if _, err := rand.Read(codeBytes); err != nil {
			return DeviceRegistration{}, fmt.Errorf("generate device code: %w", err)
		}
		code = strings.TrimRight(base32.StdEncoding.EncodeToString(codeBytes), "=")
	}
	a.pending[code] = &deviceRegistration{id: id, code: code, secret: secret, name: name, expiresAt: expires}
	select {
	case a.requests <- ApprovalRequest{Code: code, Device: name, ExpiresAt: expires}:
	default:
		delete(a.pending, code)
		return DeviceRegistration{}, errors.New("server registration queue is full; try again later")
	}
	return DeviceRegistration{RequestID: id, Code: code, Secret: secret, ExpiresAt: expires}, nil
}

// ApprovalRequests yields new pending enrollments for server-console approval.
func (a *DeviceAuth) ApprovalRequests() <-chan ApprovalRequest { return a.requests }

// Approve grants a device its own random bearer credential.
func (a *DeviceAuth) Approve(code string) (string, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cleanExpiredLocked(time.Now())
	registration := a.pending[strings.ToUpper(strings.TrimSpace(code))]
	if registration == nil {
		return "", "", errRegistrationNotFound
	}
	if registration.token != "" {
		return "", "", errors.New("registration already approved")
	}
	token, err := randomText(32)
	if err != nil {
		return "", "", fmt.Errorf("generate device credential: %w", err)
	}
	hash := sha256.Sum256([]byte(token))
	a.tokens[hex.EncodeToString(hash[:])] = registration.name
	if err := a.persistLocked(); err != nil {
		delete(a.tokens, hex.EncodeToString(hash[:]))
		return "", "", err
	}
	registration.token = token
	return registration.name, token, nil
}

// Poll returns an empty token while approval is pending, and the credential
// after approval. The request secret is required in addition to the request ID.
func (a *DeviceAuth) Poll(id, secret string) (string, bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cleanExpiredLocked(time.Now())
	for _, registration := range a.pending {
		if registration.id == id {
			if subtleStringCompare(registration.secret, secret) != 1 {
				return "", false, errRegistrationNotFound
			}
			return registration.token, registration.token != "", nil
		}
	}
	return "", false, errRegistrationNotFound
}

// Authenticate accepts a configured bootstrap token or an approved device token.
func (a *DeviceAuth) Authenticate(token string) bool {
	if token == "" {
		return false
	}
	hash := sha256.Sum256([]byte(token))
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.tokens[hex.EncodeToString(hash[:])]
	return ok
}

func (a *DeviceAuth) cleanExpiredLocked(now time.Time) {
	for code, registration := range a.pending {
		if !now.Before(registration.expiresAt) {
			delete(a.pending, code)
		}
	}
}

func (a *DeviceAuth) persistLocked() error {
	data, err := json.MarshalIndent(storedDeviceTokens{Tokens: a.tokens}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode device credentials: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(a.path), 0700); err != nil {
		return fmt.Errorf("create device credential directory: %w", err)
	}
	temp, err := os.CreateTemp(filepath.Dir(a.path), ".device-credentials-*")
	if err != nil {
		return fmt.Errorf("create device credential file: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("secure device credential file: %w", err)
	}
	if _, err := temp.Write(append(data, '\n')); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write device credentials: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync device credentials: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close device credentials: %w", err)
	}
	if err := os.Rename(tempName, a.path); err != nil {
		return fmt.Errorf("install device credentials: %w", err)
	}
	return nil
}

// short comparison avoids a direct early-exit comparison of request secrets.
func subtleStringCompare(a, b string) int {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b))
}
