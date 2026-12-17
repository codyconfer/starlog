package starlogcli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/codyconfer/starlog.cli/internal/config"
	"github.com/go-keyring/keyring"
	"golang.org/x/term"
)

const connectorKeyringService = "Starlog Connectors"

func connectCommand(args []string) error {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Println("usage: starlog connect [github|google-tasks|google-calendar|slack]")
		return nil
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	reader := bufio.NewReader(os.Stdin)
	connector := ""
	if len(args) > 1 {
		return fmt.Errorf("usage: starlog connect [github|google-tasks|slack]")
	}
	if len(args) == 1 {
		connector = args[0]
	} else {
		fmt.Println("Connect a service:")
		fmt.Println("  1) GitHub")
		fmt.Println("  2) Google Tasks")
		fmt.Println("  3) Slack Lists")
		fmt.Println("  4) Google Calendar")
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
		default:
			return fmt.Errorf("please choose 1, 2, 3, or 4")
		}
	}
	switch connector {
	case "github":
		if _, err := exec.LookPath("gh"); err != nil {
			return fmt.Errorf("GitHub CLI (gh) is required; install it and run `gh auth login` first")
		}
		if _, err := exec.Command("gh", "auth", "token").Output(); err != nil {
			return fmt.Errorf("GitHub CLI is not authenticated; run `gh auth login` first")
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
		fmt.Println("Create a Slack app token with lists:read and lists:write scopes, install it in your workspace, and use a Slack List ID (lists require a paid workspace).")
		listID, err := askDefault(reader, "Slack List ID", cfg.SlackListsListID)
		if err != nil {
			return err
		}
		if strings.TrimSpace(listID) == "" {
			return fmt.Errorf("Slack List ID is required")
		}
		token, err := askSecret("Slack bot token (input hidden): ")
		if err != nil {
			return err
		}
		if token == "" {
			return fmt.Errorf("Slack bot token is required")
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
		fmt.Println("Create a Google OAuth access token with the https://www.googleapis.com/auth/calendar.events.readonly scope. Google access tokens expire; run this command again with a fresh token when needed.")
		calendarID, err := askDefault(reader, "Google Calendar ID (or primary)", cfg.GoogleCalendarID)
		if err != nil {
			return err
		}
		if strings.TrimSpace(calendarID) == "" {
			return fmt.Errorf("Google Calendar ID is required")
		}
		token, err := askSecret("Google Calendar OAuth access token (input hidden): ")
		if err != nil {
			return err
		}
		if token == "" {
			return fmt.Errorf("Google Calendar access token is required")
		}
		if err := keyring.Set(connectorKeyringService, "google-calendar-access-token", []byte(token)); err != nil {
			return fmt.Errorf("save Google Calendar token to OS keychain: %w", err)
		}
		cfg.GoogleCalendarID = strings.TrimSpace(calendarID)
		if err := config.Save("", cfg); err != nil {
			return err
		}
		fmt.Println("Google Calendar connected. Start or restart the Starlog server to use it.")
	case "google-tasks":
		fmt.Println("Create an OAuth access token with the https://www.googleapis.com/auth/tasks scope.")
		fmt.Println("Google access tokens expire; run this command again with a fresh token when needed.")
		listID, err := askDefault(reader, "Google Tasks list ID (or @default)", cfg.GoogleTasksListID)
		if err != nil {
			return err
		}
		if strings.TrimSpace(listID) == "" {
			return fmt.Errorf("Google Tasks list ID is required")
		}
		token, err := askSecret("Google OAuth access token (input hidden): ")
		if err != nil {
			return err
		}
		if token == "" {
			return fmt.Errorf("Google access token is required")
		}
		if err := keyring.Set(connectorKeyringService, "google-tasks-access-token", []byte(token)); err != nil {
			return fmt.Errorf("save Google token to OS keychain: %w", err)
		}
		cfg.GoogleTasksListID = strings.TrimSpace(listID)
		if err := config.Save("", cfg); err != nil {
			return err
		}
		fmt.Println("Google Tasks connected. Start or restart the Starlog server to use it.")
	default:
		return fmt.Errorf("unknown connector %q (choose github, google-tasks, google-calendar, or slack)", connector)
	}
	return nil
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
