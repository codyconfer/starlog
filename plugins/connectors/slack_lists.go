package connectors

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/codyconfer/starlog.cli/internal/timeline"
)

const slackListsID = "slack-lists"
const slackTaskKind = "TASK"
const slackListsAPI = "https://slack.com/api/"

// SlackLists exposes a configured Slack List as task items.
type SlackLists struct {
	listID string
	token  string
	client *http.Client
}

func NewSlackLists(listID, token string) (SlackLists, error) {
	if strings.TrimSpace(listID) == "" || strings.TrimSpace(token) == "" {
		return SlackLists{}, fmt.Errorf("Slack Lists requires a list ID and bot token")
	}
	return SlackLists{listID: listID, token: token, client: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (s SlackLists) ID() string { return slackListsID }

func (s SlackLists) Actions() []timeline.Action {
	return []timeline.Action{{ID: "complete", Label: "Complete task", Kind: slackTaskKind, Run: s.complete}}
}

type slackListColumn struct {
	ID      string `json:"id"`
	Key     string `json:"key"`
	Type    string `json:"type"`
	Primary bool   `json:"is_primary_column"`
}
type slackListField struct {
	ColumnID string   `json:"column_id"`
	Key      string   `json:"key"`
	Value    any      `json:"value"`
	Text     string   `json:"text"`
	Checkbox *bool    `json:"checkbox"`
	Select   []string `json:"select"`
	Date     []string `json:"date"`
	User     []string `json:"user"`
}
type slackListRow struct {
	ID      string           `json:"id"`
	Fields  []slackListField `json:"fields"`
	Updated string           `json:"updated_timestamp"`
}
type slackListsResponse struct {
	OK       bool           `json:"ok"`
	Error    string         `json:"error"`
	Items    []slackListRow `json:"items"`
	Metadata struct {
		NextCursor string `json:"next_cursor"`
	} `json:"response_metadata"`
	List struct {
		Schema []slackListColumn `json:"schema"`
	} `json:"list_metadata"`
}

func (s SlackLists) itemPrefix() string {
	return s.ID() + ":" + base64.RawURLEncoding.EncodeToString([]byte(s.listID)) + ":"
}

func (s SlackLists) Fetch(ctx context.Context, from, to time.Time) ([]timeline.Item, error) {
	query := map[string]any{"list_id": s.listID, "limit": 100, "include_list": true}
	var items []timeline.Item
	var titleColumn, completedColumn string
	for range 100 {
		var page slackListsResponse
		if err := s.request(ctx, "slackLists.items.list", query, &page); err != nil {
			return nil, err
		}
		if titleColumn == "" {
			for _, col := range page.List.Schema {
				if col.Primary {
					titleColumn = col.ID
				}
				if col.Type == "todo_completed" {
					completedColumn = col.ID
				}
			}
		}
		for _, row := range page.Items {
			updated, err := strconv.ParseInt(row.Updated, 10, 64)
			if err != nil {
				continue
			}
			updatedAt := time.Unix(updated, 0).UTC()
			if updatedAt.Before(from) || !updatedAt.Before(to) {
				continue
			}
			var title, status, detail string
			for _, field := range row.Fields {
				if field.ColumnID == titleColumn {
					title = field.Text
				}
				if field.ColumnID == completedColumn && field.Checkbox != nil && *field.Checkbox {
					status = "completed"
				}
				if field.ColumnID != titleColumn && field.Text != "" {
					if detail != "" {
						detail += " · "
					}
					detail += field.Text
				}
			}
			if row.ID == "" || title == "" {
				continue
			}
			items = append(items, timeline.Item{ID: s.itemPrefix() + base64.RawURLEncoding.EncodeToString([]byte(row.ID)), Source: s.ID(), Kind: slackTaskKind, SearchKeyword: "task", Title: title, Detail: detail, Status: status, StartAt: updatedAt, UpdatedAt: &updatedAt})
		}
		if page.Metadata.NextCursor == "" {
			return items, nil
		}
		query["cursor"] = page.Metadata.NextCursor
	}
	return nil, fmt.Errorf("Slack Lists pagination limit exceeded")
}

func (s SlackLists) complete(ctx context.Context, item timeline.Item) error {
	encoded, ok := strings.CutPrefix(item.ID, s.itemPrefix())
	rowID, err := base64.RawURLEncoding.DecodeString(encoded)
	if !ok || err != nil || len(rowID) == 0 {
		return timeline.ErrActionNotFound
	}
	var page slackListsResponse
	if err := s.request(ctx, "slackLists.items.list", map[string]any{"list_id": s.listID, "limit": 1, "include_list": true}, &page); err != nil {
		return err
	}
	var completedColumn string
	for _, col := range page.List.Schema {
		if col.Type == "todo_completed" {
			completedColumn = col.ID
			break
		}
	}
	if completedColumn == "" {
		return fmt.Errorf("Slack List is not in to-do mode")
	}
	body := map[string]any{"list_id": s.listID, "cells": []any{map[string]any{"row_id": string(rowID), "column_id": completedColumn, "checkbox": true}}}
	var result struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := s.request(ctx, "slackLists.items.update", body, &result); err != nil {
		return err
	}
	return nil
}

func (s SlackLists) request(ctx context.Context, method string, payload any, dest any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, slackListsAPI+method, strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Accept", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Slack API returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	var envelope struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return err
	}
	if !envelope.OK {
		return fmt.Errorf("Slack API %s: %s", method, envelope.Error)
	}
	if err := json.Unmarshal(data, dest); err != nil {
		return err
	}
	return nil
}
