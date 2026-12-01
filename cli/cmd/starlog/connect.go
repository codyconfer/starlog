package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/codyconfer/starlog/cli/internal/config"
	"github.com/go-keyring/keyring"
	"golang.org/x/term"
)

const connectorKeyringService = "Starlog Connectors"

func connectCommand(args []string) error {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Println("usage: starlog connect [github|google-tasks]")
		return nil
	}
	cfg, err := config.Load("")
	if err != nil {
		return err
	}
	reader := bufio.NewReader(os.Stdin)
	connector := ""
	if len(args) > 1 {
		return fmt.Errorf("usage: starlog connect [github|google-tasks]")
	}
	if len(args) == 1 {
		connector = args[0]
	} else {
		fmt.Println("Connect a service:")
		fmt.Println("  1) GitHub")
		fmt.Println("  2) Google Tasks")
		choice, err := ask(reader, "Choose 1 or 2: ")
		if err != nil {
			return err
		}
		switch choice {
		case "1":
			connector = "github"
		case "2":
			connector = "google-tasks"
		default:
			return fmt.Errorf("please choose 1 or 2")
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
		if err := saveConfig(cfg); err != nil {
			return err
		}
		fmt.Println("GitHub connected using gh. Start or restart the Starlog server to use it.")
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
		if err := saveConfig(cfg); err != nil {
			return err
		}
		fmt.Println("Google Tasks connected. Start or restart the Starlog server to use it.")
	default:
		return fmt.Errorf("unknown connector %q (choose github or google-tasks)", connector)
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

func saveConfig(cfg config.Config) error {
	path := os.Getenv("STARLOG_CONFIG")
	if path == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		path = filepath.Join(dir, "starlog", "config.json")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return config.Save(path, cfg)
}
