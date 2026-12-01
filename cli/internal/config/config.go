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
	GitHubToken         string `json:"github_token"`
	GitHubUser          string `json:"github_user"`
}

// Load reads a JSON configuration file. An empty path reads STARLOG_CONFIG,
// then defaults to ~/.config/starlog/config.json. Missing files yield zero values.
func Save(path string, cfg Config) error {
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

func Load(path string) (Config, error) {
	if path == "" {
		path = os.Getenv("STARLOG_CONFIG")
	}
	if path == "" {
		home, err := os.UserConfigDir()
		if err != nil {
			return Config{}, err
		}
		path = home + string(os.PathSeparator) + "starlog" + string(os.PathSeparator) + "config.json"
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
