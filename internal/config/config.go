// Package config loads Starlog settings from a JSON configuration file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type Config struct {
	InfoBackground      string `json:"info_background"`
	WarningBackground   string `json:"warning_background"`
	ErrorBackground     string `json:"error_background"`
	SuccessBackground   string `json:"success_background"`
	DatabasePath        string `json:"database_path"`
	SyncIntervalSeconds int    `json:"sync_interval_seconds"`
	Address             string `json:"address"`
	Token               string `json:"token"`
	ActionToken         string `json:"action_token"`
	GoogleTasksListID   string `json:"google_tasks_list_id"`
	GoogleCalendarID    string `json:"google_calendar_id"`
	SlackListsListID    string `json:"slack_lists_list_id"`
	GitHubToken         string `json:"github_token"`
	GitHubUser          string `json:"github_user"`
	GrafanaGCXEnabled   bool   `json:"grafana_gcx_enabled"`
	GrafanaGCXContext   string `json:"grafana_gcx_context"`
	GrafanaAlertArgs    string `json:"grafana_alert_args"`
	GrafanaIncidentArgs string `json:"grafana_incident_args"`
}

// DefaultDir returns Starlog's directory within the OS user config directory.
func DefaultDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "starlog"), nil
}

// ResolveDatabasePath uses an explicit path unchanged. For an empty path it
// creates the default directory and returns the path to timeline.db within it.
func ResolveDatabasePath(path string) (string, error) {
	if path != "" {
		return path, nil
	}
	dir, err := DefaultDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	return filepath.Join(dir, "timeline.db"), nil
}

// ResolveConfigPath returns the config path selected by an explicit path, STARLOG_CONFIG, or the OS default.
func ResolveConfigPath(path string) (string, error) {
	if path == "" {
		path = os.Getenv("STARLOG_CONFIG")
	}
	if path != "" {
		return path, nil
	}
	dir, err := DefaultDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// Save writes a JSON configuration file using the same path rules as Load.
func Save(path string, cfg Config) error {
	path, err := ResolveConfigPath(path)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	if err := os.Chmod(path, 0600); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("secure config: %w", err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

// Load reads a JSON configuration file. An empty path uses STARLOG_CONFIG,
// then falls back to config.json in DefaultDir. Missing files yield zero values.
func Load(path string) (Config, error) {
	path, err := ResolveConfigPath(path)
	if err != nil {
		return Config{}, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	return cfg, nil
}
