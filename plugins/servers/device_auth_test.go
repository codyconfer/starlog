package servers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeviceRegistrationApprovalPersistsOnlyTokenHash(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	auth, err := NewDeviceAuth(path)
	if err != nil {
		t.Fatal(err)
	}
	registration, err := auth.Request("test phone")
	if err != nil {
		t.Fatal(err)
	}
	if len(registration.Code) != 8 {
		t.Fatalf("code has %d characters, want 8", len(registration.Code))
	}
	if _, approved, err := auth.Poll(registration.RequestID, registration.Secret); err != nil || approved {
		t.Fatalf("poll before approval = approved %v, err %v", approved, err)
	}
	if _, _, err := auth.Poll(registration.RequestID, "wrong-secret"); err == nil {
		t.Fatal("poll accepted the wrong request secret")
	}
	name, token, err := auth.Approve(registration.Code)
	if err != nil || name != "test phone" || token == "" {
		t.Fatalf("approve = %q, %q, %v", name, token, err)
	}
	if !auth.Authenticate(token) || auth.Authenticate("wrong-token") {
		t.Fatal("device token authentication failed")
	}
	polled, approved, err := auth.Poll(registration.RequestID, registration.Secret)
	if err != nil || !approved || polled != token {
		t.Fatalf("poll after approval = %q, %v, %v", polled, approved, err)
	}
	if _, _, err := auth.Approve(registration.Code); err == nil {
		t.Fatal("registration was approved more than once")
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stored, []byte(token)) {
		t.Fatal("credential file contains the raw device token")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("credential file mode = %o, want 600", info.Mode().Perm())
	}
	reloaded, err := NewDeviceAuth(path)
	if err != nil || !reloaded.Authenticate(token) {
		t.Fatalf("persisted credential did not reload: %v", err)
	}
}

func TestDeviceRegistrationHTTPRoutes(t *testing.T) {
	auth, err := NewDeviceAuth(filepath.Join(t.TempDir(), "devices.json"))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	auth.registerRoutes(mux)
	request := httptest.NewRequest(http.MethodPost, "/v1/device-registrations", strings.NewReader(`{"device_name":"test"}`))
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("request status %d: %s", response.Code, response.Body.String())
	}
	var registration DeviceRegistration
	if err := json.NewDecoder(response.Body).Decode(&registration); err != nil {
		t.Fatal(err)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("registration response was cacheable")
	}
	if _, _, err := auth.Approve(registration.Code); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(deviceRegistrationPoll{RequestID: registration.RequestID, Secret: registration.Secret})
	poll := httptest.NewRequest(http.MethodPost, "/v1/device-registrations/poll", bytes.NewReader(body))
	pollResponse := httptest.NewRecorder()
	mux.ServeHTTP(pollResponse, poll)
	if pollResponse.Code != http.StatusOK {
		t.Fatalf("poll status %d: %s", pollResponse.Code, pollResponse.Body.String())
	}
	var result struct {
		Approved bool   `json:"approved"`
		Token    string `json:"token"`
	}
	if err := json.NewDecoder(pollResponse.Body).Decode(&result); err != nil || !result.Approved || result.Token == "" {
		t.Fatalf("poll result = %+v, %v", result, err)
	}
}

func TestDeviceAuthPendingRegistrationLimit(t *testing.T) {
	auth, err := NewDeviceAuth(filepath.Join(t.TempDir(), "devices.json"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < cap(auth.requests); i++ {
		if _, err := auth.Request("device"); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	if _, err := auth.Request("overflow"); err == nil {
		t.Fatal("accepted registration beyond pending request limit")
	}
}
