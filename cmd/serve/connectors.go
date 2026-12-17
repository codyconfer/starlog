package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/codyconfer/starlog.cli/internal/config"
	"github.com/codyconfer/starlog.cli/internal/timeline"
	"github.com/codyconfer/starlog.cli/plugins/connectors"
	"github.com/go-keyring/keyring"
)

func newRegistry(cfg config.Config) (*timeline.Registry, error) {
	registry := connectors.DemoRegistry(time.Now())
	if cfg.GitHubUser != "" {
		if token, err := exec.Command("gh", "auth", "token").Output(); err == nil && len(token) > 0 {
			if err := registry.Register(connectors.NewGitHub(strings.TrimSpace(string(token)), cfg.GitHubUser)); err != nil {
				return nil, err
			}
		}
	}
	if cfg.SlackListsListID != "" {
		token, err := keyring.Get("Starlog Connectors", "slack-lists-bot-token")
		if err != nil {
			return nil, fmt.Errorf("Slack Lists is configured but the bot token is unavailable: %w", err)
		}
		slack, err := connectors.NewSlackLists(cfg.SlackListsListID, string(token))
		if err != nil {
			return nil, err
		}
		if err := registry.Register(slack); err != nil {
			return nil, err
		}
	}
	if cfg.GoogleCalendarID != "" {
		token := os.Getenv("STARLOG_GOOGLE_CALENDAR_ACCESS_TOKEN")
		if token == "" {
			if stored, err := keyring.Get("Starlog Connectors", "google-calendar-access-token"); err == nil {
				token = string(stored)
			}
		}
		calendar, err := connectors.NewGoogleCalendar(cfg.GoogleCalendarID, token)
		if err != nil {
			return nil, err
		}
		if err := registry.Register(calendar); err != nil {
			return nil, err
		}
	}
	if cfg.GoogleTasksListID != "" {
		token := os.Getenv("STARLOG_GOOGLE_TASKS_ACCESS_TOKEN")
		if token == "" {
			if stored, err := keyring.Get("Starlog Connectors", "google-tasks-access-token"); err == nil {
				token = string(stored)
			}
		}
		google, err := connectors.NewGoogleTasks(cfg.GoogleTasksListID, token)
		if err != nil {
			return nil, err
		}
		if err := registry.Register(google); err != nil {
			return nil, err
		}
	}
	return registry, nil
}
