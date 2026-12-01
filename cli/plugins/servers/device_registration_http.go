package servers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

func (a *DeviceAuth) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/device-registrations", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var body struct {
			DeviceName string `json:"device_name"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil {
			http.Error(w, "invalid registration request", http.StatusBadRequest)
			return
		}
		registration, err := a.Request(body.DeviceName)
		if err != nil {
			http.Error(w, "invalid device name", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(registration)
	})
	mux.HandleFunc("POST /v1/device-registrations/poll", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var body struct {
			RequestID string `json:"request_id"`
			Secret    string `json:"secret"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil || body.RequestID == "" || body.Secret == "" {
			http.Error(w, "invalid registration poll", http.StatusBadRequest)
			return
		}
		token, approved, err := a.Poll(body.RequestID, body.Secret)
		if errors.Is(err, errRegistrationNotFound) {
			http.Error(w, "registration not found or expired", http.StatusGone)
			return
		}
		if err != nil {
			http.Error(w, "registration unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Approved bool   `json:"approved"`
			Token    string `json:"token,omitempty"`
		}{approved, token})
	})
}

func bearerToken(header string) string {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(header, prefix))
}

func authorized(header, staticToken string, devices *DeviceAuth) bool {
	token := bearerToken(header)
	if token == "" {
		return false
	}
	if staticToken != "" && subtleStringCompare(token, staticToken) == 1 {
		return true
	}
	return devices != nil && devices.Authenticate(token)
}
