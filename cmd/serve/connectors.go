package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/codyconfer/starlog/internal/config"
	"github.com/codyconfer/starlog/internal/googleauth"
	"github.com/codyconfer/starlog/internal/timeline"
	"github.com/codyconfer/starlog/plugins/connectors"
	"github.com/go-keyring/keyring"
)

func googleTokenSource(connector, envVar, credentialsKey, legacyTokenKey string) (googleauth.Source, error) {
	if token := os.Getenv(envVar); token != "" {
		return googleauth.StaticSource(token), nil
	}
	if data, err := keyring.Get("Starlog Connectors", credentialsKey); err == nil {
		credentials, err := googleauth.DecodeCredentials(data)
		if err != nil {
			return nil, err
		}
		return googleauth.NewTokenSource(credentials)
	}
	if token, err := keyring.Get("Starlog Connectors", legacyTokenKey); err == nil && len(token) > 0 {
		return googleauth.StaticSource(string(token)), nil
	}
	return nil, fmt.Errorf("run `starlog connect %s` to authorize", connector)
}

func newRegistry(cfg config.Config) (*timeline.Registry, error) {
	registry := connectors.DemoRegistry(time.Now())
	if cfg.GrafanaGCXEnabled {
		if err := registry.Register(connectors.NewGCX(cfg.GrafanaGCXContext, strings.Fields(cfg.GrafanaAlertArgs), strings.Fields(cfg.GrafanaIncidentArgs))); err != nil {
			return nil, err
		}
	}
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
		source, err := googleTokenSource("google-calendar", "STARLOG_GOOGLE_CALENDAR_ACCESS_TOKEN", "google-calendar-oauth-credentials", "google-calendar-access-token")
		if err != nil {
			return nil, fmt.Errorf("google Calendar credentials unavailable: %w", err)
		}
		calendar, err := connectors.NewGoogleCalendarWithTokenSource(cfg.GoogleCalendarID, source)
		if err != nil {
			return nil, err
		}
		if err := registry.Register(calendar); err != nil {
			return nil, err
		}
	}
	if cfg.GoogleTasksListID != "" {
		source, err := googleTokenSource("google-tasks", "STARLOG_GOOGLE_TASKS_ACCESS_TOKEN", "google-tasks-oauth-credentials", "google-tasks-access-token")
		if err != nil {
			return nil, fmt.Errorf("google Tasks credentials unavailable: %w", err)
		}
		google, err := connectors.NewGoogleTasksWithTokenSource(cfg.GoogleTasksListID, source)
		if err != nil {
			return nil, err
		}
		if err := registry.Register(google); err != nil {
			return nil, err
		}
	}
	return registry, nil
}
