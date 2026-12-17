package starlogcli

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/codyconfer/starlog/internal/config"
	"github.com/codyconfer/starlog/internal/googleauth"
	"github.com/go-keyring/keyring"
	"golang.org/x/term"
)

const connectorKeyringService = "Starlog Connectors"

func connectCommand(args []string) error {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Println("usage: starlog connect [github|google-tasks|google-calendar|slack|gcx]")
		return nil
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	reader := bufio.NewReader(os.Stdin)
	connector := ""
	if len(args) > 1 {
		return fmt.Errorf("usage: starlog connect [github|google-tasks|google-calendar|slack|gcx]")
	}
	if len(args) == 1 {
		connector = args[0]
	} else {
		fmt.Println("Connect a service:")
		fmt.Println("  1) GitHub")
		fmt.Println("  2) Google Tasks")
		fmt.Println("  3) Slack Lists")
		fmt.Println("  4) Google Calendar")
		fmt.Println("  5) Grafana (gcx)")
		choice, err := ask(reader, "Choose 1, 2, 3, or 4: ")
		if err != nil {
			return err
		}
		switch choice {
		case "1":
			connector = "github"
		case "2":
			connector = "google-tasks"
		case "3":
			connector = "slack"
		case "4":
			connector = "google-calendar"
		case "5":
			connector = "gcx"
		default:
			return fmt.Errorf("please choose 1, 2, 3, or 4")
		}
	}
	switch connector {
	case "gcx":
		if _, err := exec.LookPath("gcx"); err != nil {
			return fmt.Errorf("Grafana CLI (gcx) is required; install gcx and authenticate with `gcx login`")
		}
		if _, err := exec.Command("gcx", "version").Output(); err != nil {
			return fmt.Errorf("gcx is unavailable; install it and authenticate with `gcx login`: %w", err)
		}
		cfg.GrafanaGCXContext, err = askDefault(reader, "gcx context (blank for current)", cfg.GrafanaGCXContext)
		if err != nil {
			return err
		}
		cfg.GrafanaGCXEnabled = true
		if err := config.Save("", cfg); err != nil {
			return err
		}
		fmt.Println("Grafana connected through gcx. Alert instances and IRM incidents will be synced. Set grafana_alert_args and grafana_incident_args in config to apply gcx filters.")
	case "github":
		if _, err := exec.LookPath("gh"); err != nil {
			return fmt.Errorf("github CLI (gh) is required; install it and run `gh auth login` first")
		}
		if _, err := exec.Command("gh", "auth", "token").Output(); err != nil {
			return fmt.Errorf("github CLI is not authenticated; run `gh auth login` first")
		}
		userBytes, err := exec.Command("gh", "api", "user", "--jq", ".login").Output()
		if err != nil {
			return fmt.Errorf("get GitHub username using gh: %w", err)
		}
		cfg.GitHubUser = strings.TrimSpace(string(userBytes))
		if cfg.GitHubUser == "" {
			return fmt.Errorf("gh returned an empty GitHub username")
		}
		if err := config.Save("", cfg); err != nil {
			return err
		}
		fmt.Println("GitHub connected using gh. Start or restart the Starlog server to use it.")
	case "slack":
		fmt.Println("Slack OAuth requires an app with lists:read and lists:write bot scopes and this redirect URL:")
		fmt.Println("  http://localhost:8765/slack/oauth/callback")
		fmt.Println("Workspace app approval policies still apply; Slack Lists require a paid workspace.")
		clientID, err := askDefault(reader, "Slack app Client ID", os.Getenv("STARLOG_SLACK_CLIENT_ID"))
		if err != nil {
			return err
		}
		if clientID == "" {
			return fmt.Errorf("slack app client ID is required (or set STARLOG_SLACK_CLIENT_ID)")
		}
		clientSecret, err := askSecret("Slack app Client Secret (input hidden): ")
		if err != nil {
			return err
		}
		if clientSecret == "" {
			return fmt.Errorf("slack app client secret is required")
		}
		listID, err := askDefault(reader, "Slack List ID", cfg.SlackListsListID)
		if err != nil {
			return err
		}
		if strings.TrimSpace(listID) == "" {
			return fmt.Errorf("slack list ID is required")
		}
		token, err := slackOAuthConnect(clientID, clientSecret)
		if err != nil {
			return err
		}
		if err := keyring.Set(connectorKeyringService, "slack-lists-bot-token", []byte(token)); err != nil {
			return fmt.Errorf("save Slack token to OS keychain: %w", err)
		}
		cfg.SlackListsListID = strings.TrimSpace(listID)
		if err := config.Save("", cfg); err != nil {
			return err
		}
		fmt.Println("Slack Lists connected. Start or restart the Starlog server to use it.")
	case "google-calendar":
		calendarID, err := askDefault(reader, "Google Calendar ID (or primary)", cfg.GoogleCalendarID)
		if err != nil {
			return err
		}
		if strings.TrimSpace(calendarID) == "" {
			return fmt.Errorf("calendar ID is required")
		}
		credentials, err := promptGoogleOAuth(reader, "https://www.googleapis.com/auth/calendar.events.readonly")
		if err != nil {
			return err
		}
		data, err := credentials.Encode()
		if err != nil {
			return err
		}
		if err := keyring.Set(connectorKeyringService, "google-calendar-oauth-credentials", data); err != nil {
			return fmt.Errorf("save Google Calendar credentials to OS keychain: %w", err)
		}
		cfg.GoogleCalendarID = strings.TrimSpace(calendarID)
		if err := config.Save("", cfg); err != nil {
			return err
		}
		fmt.Println("Google Calendar connected. Tokens refresh automatically. Start or restart the Starlog server to use it.")
	case "google-tasks":
		listID, err := askDefault(reader, "Google Tasks list ID (or @default)", cfg.GoogleTasksListID)
		if err != nil {
			return err
		}
		if strings.TrimSpace(listID) == "" {
			return fmt.Errorf("tasks list ID is required")
		}
		credentials, err := promptGoogleOAuth(reader, "https://www.googleapis.com/auth/tasks")
		if err != nil {
			return err
		}
		data, err := credentials.Encode()
		if err != nil {
			return err
		}
		if err := keyring.Set(connectorKeyringService, "google-tasks-oauth-credentials", data); err != nil {
			return fmt.Errorf("save Google Tasks credentials to OS keychain: %w", err)
		}
		cfg.GoogleTasksListID = strings.TrimSpace(listID)
		if err := config.Save("", cfg); err != nil {
			return err
		}
		fmt.Println("Google Tasks connected. Tokens refresh automatically. Start or restart the Starlog server to use it.")
	default:
		return fmt.Errorf("unknown connector %q (choose github, google-tasks, google-calendar, or slack)", connector)
	}
	return nil
}

const slackRedirectURL = "http://localhost:8765/slack/oauth/callback"
const googleRedirectURL = "http://localhost:8766/google/oauth/callback"

func promptGoogleOAuth(reader *bufio.Reader, scope string) (googleauth.Credentials, error) {
	fmt.Println("Google OAuth needs an OAuth client ID and client secret. Register this redirect URI in Google Cloud:")
	fmt.Println("  " + googleRedirectURL)
	clientID, err := askDefault(reader, "Google OAuth Client ID", os.Getenv("STARLOG_GOOGLE_CLIENT_ID"))
	if err != nil {
		return googleauth.Credentials{}, err
	}
	if clientID == "" {
		return googleauth.Credentials{}, fmt.Errorf("google OAuth client ID is required (or set STARLOG_GOOGLE_CLIENT_ID)")
	}
	clientSecret, err := askSecret("Google OAuth Client Secret (input hidden): ")
	if err != nil {
		return googleauth.Credentials{}, err
	}
	if clientSecret == "" {
		return googleauth.Credentials{}, fmt.Errorf("google OAuth client secret is required")
	}
	return googleOAuthConnect(clientID, clientSecret, scope)
}

func googleOAuthConnect(clientID, clientSecret, scope string) (googleauth.Credentials, error) {
	stateBytes := make([]byte, 32)
	if _, err := rand.Read(stateBytes); err != nil {
		return googleauth.Credentials{}, fmt.Errorf("generate Google OAuth state: %w", err)
	}
	state := hex.EncodeToString(stateBytes)
	listener, err := net.Listen("tcp", "localhost:8766")
	if err != nil {
		return googleauth.Credentials{}, fmt.Errorf("start Google OAuth callback listener on localhost:8766: %w", err)
	}
	defer func() { _ = listener.Close() }()
	type callbackResult struct {
		code string
		err  error
	}
	result := make(chan callbackResult, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/google/oauth/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != state {
			http.Error(w, "Invalid OAuth state. You can close this page.", http.StatusBadRequest)
			select {
			case result <- callbackResult{err: fmt.Errorf("google OAuth state did not match")}:
			default:
			}
			return
		}
		if oauthErr := r.URL.Query().Get("error"); oauthErr != "" {
			http.Error(w, "Google authorization was not completed. You can close this page.", http.StatusBadRequest)
			select {
			case result <- callbackResult{err: fmt.Errorf("google authorization failed: %s", oauthErr)}:
			default:
			}
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" {
			http.Error(w, "Google did not return an authorization code. You can close this page.", http.StatusBadRequest)
			select {
			case result <- callbackResult{err: fmt.Errorf("google OAuth callback did not include a code")}:
			default:
			}
			return
		}
		_, _ = fmt.Fprintln(w, "Google authorization received. You can close this page and return to Starlog.")
		select {
		case result <- callbackResult{code: code}:
		default:
		}
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Shutdown(context.Background()) }()

	params := url.Values{
		"client_id": {clientID}, "redirect_uri": {googleRedirectURL}, "response_type": {"code"},
		"scope": {scope}, "state": {state}, "access_type": {"offline"}, "prompt": {"consent"},
	}
	authorizeURL := "https://accounts.google.com/o/oauth2/v2/auth?" + params.Encode()
	fmt.Println("Opening Google authorization in your browser. If it does not open, visit:")
	fmt.Println(authorizeURL)
	openBrowser(authorizeURL)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var callback callbackResult
	select {
	case callback = <-result:
	case <-ctx.Done():
		return googleauth.Credentials{}, fmt.Errorf("timed out waiting for Google authorization")
	}
	if callback.err != nil {
		return googleauth.Credentials{}, callback.err
	}
	form := url.Values{
		"client_id": {clientID}, "client_secret": {clientSecret}, "code": {callback.code},
		"redirect_uri": {googleRedirectURL}, "grant_type": {"authorization_code"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/token", strings.NewReader(form.Encode()))
	if err != nil {
		return googleauth.Credentials{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return googleauth.Credentials{}, fmt.Errorf("exchange Google OAuth code: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var tokenResult struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		Error        string `json:"error"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(&tokenResult); err != nil {
		return googleauth.Credentials{}, fmt.Errorf("decode Google OAuth response: %w", err)
	}
	if resp.StatusCode != http.StatusOK || tokenResult.AccessToken == "" || tokenResult.RefreshToken == "" {
		if tokenResult.Error == "" {
			tokenResult.Error = resp.Status
		}
		return googleauth.Credentials{}, fmt.Errorf("google OAuth failed (refresh token required): %s", tokenResult.Error)
	}
	return googleauth.Credentials{
		ClientID: clientID, ClientSecret: clientSecret, RefreshToken: tokenResult.RefreshToken,
		AccessToken: tokenResult.AccessToken, Expiry: time.Now().Add(time.Duration(tokenResult.ExpiresIn) * time.Second),
	}, nil
}

func slackOAuthConnect(clientID, clientSecret string) (string, error) {
	stateBytes := make([]byte, 32)
	if _, err := rand.Read(stateBytes); err != nil {
		return "", fmt.Errorf("generate Slack OAuth state: %w", err)
	}
	state := hex.EncodeToString(stateBytes)
	listener, err := net.Listen("tcp", "localhost:8765")
	if err != nil {
		return "", fmt.Errorf("start Slack OAuth callback listener on localhost:8765: %w", err)
	}
	defer func() { _ = listener.Close() }()

	type callbackResult struct {
		code string
		err  error
	}
	result := make(chan callbackResult, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/slack/oauth/callback", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != state {
			http.Error(w, "Invalid OAuth state. You can close this page.", http.StatusBadRequest)
			select {
			case result <- callbackResult{err: fmt.Errorf("slack OAuth state did not match")}:
			default:
			}
			return
		}
		if oauthErr := r.URL.Query().Get("error"); oauthErr != "" {
			http.Error(w, "Slack authorization was not completed. You can close this page.", http.StatusBadRequest)
			select {
			case result <- callbackResult{err: fmt.Errorf("slack authorization failed: %s", oauthErr)}:
			default:
			}
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" {
			http.Error(w, "Slack did not return an authorization code. You can close this page.", http.StatusBadRequest)
			select {
			case result <- callbackResult{err: fmt.Errorf("slack OAuth callback did not include a code")}:
			default:
			}
			return
		}
		_, _ = fmt.Fprintln(w, "Slack authorization received. You can close this page and return to Starlog.")
		select {
		case result <- callbackResult{code: code}:
		default:
		}
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Shutdown(context.Background()) }()

	params := url.Values{
		"client_id":    {clientID},
		"scope":        {"lists:read,lists:write"},
		"redirect_uri": {slackRedirectURL},
		"state":        {state},
	}
	authorizeURL := "https://slack.com/oauth/v2/authorize?" + params.Encode()
	fmt.Println("Opening Slack authorization in your browser. If it does not open, visit:")
	fmt.Println(authorizeURL)
	openBrowser(authorizeURL)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var callback callbackResult
	select {
	case callback = <-result:
	case <-ctx.Done():
		return "", fmt.Errorf("timed out waiting for Slack authorization")
	}
	if callback.err != nil {
		return "", callback.err
	}

	form := url.Values{
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"code":          {callback.code},
		"redirect_uri":  {slackRedirectURL},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://slack.com/api/oauth.v2.access", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("exchange Slack OAuth code: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var tokenResult struct {
		OK          bool   `json:"ok"`
		Error       string `json:"error"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tokenResult); err != nil {
		return "", fmt.Errorf("decode Slack OAuth response: %w", err)
	}
	if resp.StatusCode != http.StatusOK || !tokenResult.OK || tokenResult.AccessToken == "" {
		if tokenResult.Error == "" {
			tokenResult.Error = resp.Status
		}
		return "", fmt.Errorf("slack OAuth failed: %s", tokenResult.Error)
	}
	return tokenResult.AccessToken, nil
}

func openBrowser(target string) {
	var command string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		command, args = "open", []string{target}
	case "windows":
		command, args = "rundll32", []string{"url.dll,FileProtocolHandler", target}
	default:
		command, args = "xdg-open", []string{target}
	}
	if command != "" {
		_ = exec.Command(command, args...).Start()
	}
}

func ask(reader *bufio.Reader, prompt string) (string, error) {
	fmt.Print(prompt)
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func askDefault(reader *bufio.Reader, prompt, current string) (string, error) {
	if current != "" {
		prompt += " [" + current + "]"
	}
	answer, err := ask(reader, prompt+": ")
	if err != nil {
		return "", err
	}
	if answer == "" {
		return current, nil
	}
	return answer, nil
}

func askSecret(prompt string) (string, error) {
	fmt.Print(prompt)
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", fmt.Errorf("secret entry requires an interactive terminal")
	}
	bytes, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(bytes)), nil
}
