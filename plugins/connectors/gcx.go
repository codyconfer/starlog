package connectors

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/codyconfer/starlog/internal/timeline"
)

// GCX wraps Grafana's gcx CLI and exposes alert instances and IRM incidents.
type GCX struct {
	Context      string
	AlertArgs    []string
	IncidentArgs []string
}

func NewGCX(contextName string, alertArgs, incidentArgs []string) GCX {
	return GCX{Context: contextName, AlertArgs: alertArgs, IncidentArgs: incidentArgs}
}

func (g GCX) ID() string { return "grafana" }

func (g GCX) Fetch(ctx context.Context, from, to time.Time) ([]timeline.Item, error) {
	var items []timeline.Item
	for _, source := range []struct {
		kind string
		args []string
	}{
		{"alert", g.alertCommand()},
		{"incident", g.incidentCommand(from, to)},
	} {
		args := append([]string(nil), source.args...)
		args = append(args, "-o", "json")
		if g.Context != "" {
			args = append(args, "--context", g.Context)
		}
		cmd := exec.CommandContext(ctx, "gcx", args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		output, err := cmd.Output()
		if err != nil {
			if strings.TrimSpace(stderr.String()) == "" {
				return nil, fmt.Errorf("gcx %s command failed: %w", source.kind, err)
			}
			return nil, fmt.Errorf("gcx %s command failed: %s: %w", source.kind, strings.TrimSpace(stderr.String()), err)
		}
		got, err := parseGCXItems(output, source.kind, from, to)
		if err != nil {
			return nil, fmt.Errorf("decode gcx %s output: %w", source.kind, err)
		}
		items = append(items, got...)
	}
	return items, nil
}

func (g GCX) alertCommand() []string {
	args := []string{"alert", "instances", "list"}
	return append(args, g.AlertArgs...)
}

func (g GCX) incidentCommand(from, to time.Time) []string {
	args := []string{"irm", "incidents", "list", "--from", from.UTC().Format(time.RFC3339), "--to", to.UTC().Format(time.RFC3339)}
	return append(args, g.IncidentArgs...)
}

func parseGCXItems(data []byte, source string, from, to time.Time) ([]timeline.Item, error) {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	rows := gcxRows(value)
	items := make([]timeline.Item, 0, len(rows))
	for i, row := range rows {
		m, ok := row.(map[string]any)
		if !ok {
			continue
		}
		at := gcxTime(m, "startsAt", "starts_at", "createdAt", "created_at", "startAt", "start_at", "updatedAt", "updated_at", "timestamp", "time")
		if at.IsZero() || at.Before(from) || !at.Before(to) {
			continue
		}
		id := gcxString(m, "id", "uid", "fingerprint", "incidentId", "incident_id")
		if id == "" {
			id = fmt.Sprintf("%s-%d", source, i)
		}
		title := gcxString(m, "title", "name", "summary", "message", "alertname", "alertName")
		if title == "" {
			title = "Grafana " + source
		}
		status := gcxString(m, "state", "status", "phase")
		url := gcxString(m, "url", "htmlUrl", "html_url", "link")
		detail, _ := json.Marshal(m)
		kind, keyword := "ALERT", "alert"
		if source == "incident" {
			kind, keyword = "INCIDENT", "incident"
		}
		items = append(items, timeline.Item{ID: "grafana:" + source + ":" + id, Source: "grafana", Kind: kind, SearchKeyword: keyword, Title: title, StartAt: at, URL: url, Status: status, Detail: string(detail)})
	}
	return items, nil
}

func gcxRows(value any) []any {
	switch v := value.(type) {
	case []any:
		return v
	case map[string]any:
		for _, key := range []string{"items", "results", "alerts", "incidents", "data"} {
			if nested, ok := v[key]; ok {
				if rows := gcxRows(nested); rows != nil {
					return rows
				}
			}
		}
	}
	return nil
}

func gcxString(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := m[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}

func gcxTime(m map[string]any, keys ...string) time.Time {
	for _, key := range keys {
		switch value := m[key].(type) {
		case string:
			for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05Z07:00"} {
				if parsed, err := time.Parse(layout, value); err == nil {
					return parsed
				}
			}
		case float64:
			return time.UnixMilli(int64(value)).UTC()
		}
	}
	return time.Time{}
}
