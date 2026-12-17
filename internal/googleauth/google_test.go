package googleauth

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTokenSourceRefreshesAndCaches(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(body), "refresh_token=refresh-value") || !strings.Contains(string(body), "grant_type=refresh_token") {
			t.Fatalf("refresh request body=%q err=%v", body, err)
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := io.WriteString(w, `{"access_token":"new-access","expires_in":3600}`); err != nil {
			t.Errorf("write refresh response: %v", err)
		}
	}))
	defer server.Close()

	source, err := NewTokenSource(Credentials{
		ClientID: "client", ClientSecret: "secret", RefreshToken: "refresh-value",
		AccessToken: "expired", Expiry: time.Now().Add(-time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	source.client = server.Client()
	source.tokenURL = server.URL
	for range 2 {
		token, err := source.Token(context.Background())
		if err != nil || token != "new-access" {
			t.Fatalf("token=%q err=%v", token, err)
		}
	}
	if calls != 1 {
		t.Fatalf("refresh requests=%d, want 1", calls)
	}
}

func TestCredentialsEncodeDecode(t *testing.T) {
	want := Credentials{ClientID: "id", ClientSecret: "secret", RefreshToken: "refresh"}
	data, err := want.Encode()
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeCredentials(data)
	if err != nil || got != want {
		t.Fatalf("credentials=%+v err=%v", got, err)
	}
}
