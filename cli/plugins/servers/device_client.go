package servers

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/quic-go/quic-go/http3"
)

type deviceRegistrationPoll struct {
	RequestID string `json:"request_id"`
	Secret    string `json:"secret"`
}

// RegisterDevice requests an operator-approved device credential. It prints
// the code so the user can compare it with the code displayed by the server.
func RegisterDevice(ctx context.Context, endpoint, name string, tlsConfig *tls.Config, showCode func(string)) (string, error) {
	base, err := url.Parse(strings.TrimRight(endpoint, "/"))
	if err != nil || base.Scheme != "https" || base.Host == "" || base.User != nil || (base.Path != "" && base.Path != "/") || base.RawQuery != "" || base.Fragment != "" {
		return "", fmt.Errorf("registration requires an https:// server URL")
	}
	transport := &http3.Transport{TLSClientConfig: tlsConfig}
	defer transport.Close()
	client := &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	registrationURL := base.ResolveReference(&url.URL{Path: "/v1/device-registrations"})
	body, _ := json.Marshal(struct {
		DeviceName string `json:"device_name"`
	}{name})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, registrationURL.String(), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("request device registration: %w", err)
	}
	var registration DeviceRegistration
	if err := decodeRegistrationResponse(response, &registration); err != nil {
		return "", err
	}
	if showCode != nil {
		showCode(registration.Code)
	}

	pollURL := base.ResolveReference(&url.URL{Path: "/v1/device-registrations/poll"})
	pollBody, _ := json.Marshal(deviceRegistrationPoll{RequestID: registration.RequestID, Secret: registration.Secret})
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		pollRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, pollURL.String(), bytes.NewReader(pollBody))
		if err != nil {
			return "", err
		}
		pollRequest.Header.Set("Content-Type", "application/json")
		pollResponse, err := client.Do(pollRequest)
		if err != nil {
			return "", fmt.Errorf("poll device registration: %w", err)
		}
		var result struct {
			Approved bool   `json:"approved"`
			Token    string `json:"token"`
		}
		if pollResponse.StatusCode != http.StatusOK {
			message, _ := io.ReadAll(io.LimitReader(pollResponse.Body, 4096))
			_ = pollResponse.Body.Close()
			return "", fmt.Errorf("poll device registration: HTTP %d: %s", pollResponse.StatusCode, strings.TrimSpace(string(message)))
		}
		err = json.NewDecoder(io.LimitReader(pollResponse.Body, 4096)).Decode(&result)
		_ = pollResponse.Body.Close()
		if err != nil {
			return "", fmt.Errorf("decode registration result: %w", err)
		}
		if result.Approved {
			if result.Token == "" {
				return "", fmt.Errorf("server approved registration without a credential")
			}
			return result.Token, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func decodeRegistrationResponse(response *http.Response, out *DeviceRegistration) error {
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return fmt.Errorf("request device registration: HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(message)))
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(out); err != nil {
		return fmt.Errorf("decode device registration: %w", err)
	}
	if out.Code == "" || out.RequestID == "" || out.Secret == "" {
		return fmt.Errorf("server returned an incomplete registration")
	}
	return nil
}
