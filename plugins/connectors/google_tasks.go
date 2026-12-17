package connectors

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/codyconfer/starlog/internal/googleauth"
	"github.com/codyconfer/starlog/internal/timeline"
)

const googleTasksID = "google-tasks"
const googleTaskKind = "TASK"

// GoogleTasks exposes one configured Google Tasks list.
// The access token must have the OAuth tasks scope for completing tasks.
type GoogleTasks struct {
	listID      string
	tokenSource googleauth.Source
	client      *http.Client
}

func NewGoogleTasks(listID, accessToken string) (GoogleTasks, error) {
	if strings.TrimSpace(accessToken) == "" {
		return GoogleTasks{}, fmt.Errorf("Google Tasks requires a valid list ID and OAuth access token")
	}
	return NewGoogleTasksWithTokenSource(listID, googleauth.StaticSource(accessToken))
}

func NewGoogleTasksWithTokenSource(listID string, source googleauth.Source) (GoogleTasks, error) {
	if !validGoogleTaskID(listID) || source == nil {
		return GoogleTasks{}, fmt.Errorf("google Tasks requires a valid list ID and OAuth token source")
	}
	return GoogleTasks{listID: listID, tokenSource: source, client: &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func validGoogleTaskID(id string) bool {
	return id != "" && len(id) <= 512 && id != "." && id != ".." && !strings.ContainsAny(id, "/\\%\r\n\x00")
}

func (g GoogleTasks) ID() string { return googleTasksID }

func (g GoogleTasks) Actions() []timeline.Action {
	return []timeline.Action{{ID: "complete", Label: "Complete task", Kind: googleTaskKind, Run: g.complete}}
}

type googleTask struct {
	ID          string
	Title       string
	Notes       string
	Status      string
	WebViewLink string
	Updated     time.Time
}

func (g GoogleTasks) endpoint() string {
	return "https://tasks.googleapis.com/tasks/v1/lists/" + url.PathEscape(g.listID) + "/tasks"
}

func (g GoogleTasks) itemPrefix() string {
	return g.ID() + ":" + base64.RawURLEncoding.EncodeToString([]byte(g.listID)) + ":"
}

func (g GoogleTasks) Fetch(ctx context.Context, from, to time.Time) ([]timeline.Item, error) {
	query := url.Values{"maxResults": {"100"}, "showCompleted": {"true"}, "showHidden": {"true"}, "updatedMin": {from.UTC().Format(time.RFC3339)}}
	var items []timeline.Item
	for range 100 {
		var page struct {
			Items         []googleTask
			NextPageToken string
		}
		if err := g.request(ctx, http.MethodGet, g.endpoint()+"?"+query.Encode(), "", &page); err != nil {
			return nil, err
		}
		for _, task := range page.Items {
			if !validGoogleTaskID(task.ID) || task.Updated.Before(from) || !task.Updated.Before(to) {
				continue
			}
			items = append(items, timeline.Item{
				ID: g.itemPrefix() + base64.RawURLEncoding.EncodeToString([]byte(task.ID)), Source: g.ID(),
				Kind: googleTaskKind, SearchKeyword: "task", Title: task.Title, Detail: task.Notes,
				Status: task.Status, StartAt: task.Updated, UpdatedAt: &task.Updated, URL: task.WebViewLink,
			})
		}
		if page.NextPageToken == "" {
			return items, nil
		}
		query.Set("pageToken", page.NextPageToken)
	}
	return nil, fmt.Errorf("Google Tasks pagination limit exceeded")
}

func (g GoogleTasks) complete(ctx context.Context, item timeline.Item) error {
	encoded, ok := strings.CutPrefix(item.ID, g.itemPrefix())
	taskID, err := base64.RawURLEncoding.DecodeString(encoded)
	if !ok || err != nil || !validGoogleTaskID(string(taskID)) {
		return timeline.ErrActionNotFound
	}
	var result googleTask
	if err := g.request(ctx, http.MethodPatch, g.endpoint()+"/"+url.PathEscape(string(taskID)), `{"status":"completed"}`, &result); err != nil {
		return err
	}
	if result.ID != string(taskID) || result.Status != "completed" {
		return fmt.Errorf("Google Tasks did not confirm completion")
	}
	return nil
}

func (g GoogleTasks) request(ctx context.Context, method, endpoint, body string, dest any) error {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, strings.NewReader(body))
	if err != nil {
		return err
	}
	token, err := g.tokenSource.Token(ctx)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Google Tasks API returned HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 4<<20)).Decode(dest)
}
