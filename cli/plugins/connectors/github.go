package connectors

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/codyconfer/starlog/cli/internal/timeline"
)

type GitHub struct {
	Token  string
	User   string
	Client *http.Client
}

func NewGitHub(token, user string) GitHub {
	return GitHub{Token: token, User: user, Client: &http.Client{Timeout: 15 * time.Second}}
}
func (g GitHub) ID() string { return "github" }

type ghIssue struct {
	Number        int              `json:"number"`
	Title         string           `json:"title"`
	Body          string           `json:"body"`
	HTMLURL       string           `json:"html_url"`
	UpdatedAt     time.Time        `json:"updated_at"`
	CreatedAt     time.Time        `json:"created_at"`
	PullRequest   *json.RawMessage `json:"pull_request"`
	RepositoryURL string           `json:"repository_url"`
	State         string           `json:"state"`
}

func (g GitHub) Fetch(ctx context.Context, from, to time.Time) ([]timeline.Item, error) {
	if strings.TrimSpace(g.Token) == "" {
		return nil, fmt.Errorf("GitHub token is required")
	}
	if g.User == "" {
		return nil, fmt.Errorf("GitHub username is required")
	}
	client := g.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	endpoint := "https://api.github.com/search/issues?q=" + url.QueryEscape("involves:"+g.User+" is:open") + "&sort=updated&order=desc&per_page=100"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+g.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub API returned %s", resp.Status)
	}
	var result struct {
		Items []ghIssue `json:"items"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 4<<20)).Decode(&result); err != nil {
		return nil, err
	}
	items := make([]timeline.Item, 0, len(result.Items))
	for _, issue := range result.Items {
		at := issue.UpdatedAt
		if at.IsZero() {
			at = issue.CreatedAt
		}
		if at.Before(from) || !at.Before(to) {
			continue
		}
		kind, keyword := "ISSUE", "issue"
		if issue.PullRequest != nil {
			kind, keyword = "PULL REQUEST", "pr"
		}
		items = append(items, timeline.Item{ID: fmt.Sprintf("github:%d", issue.Number), Source: "github", Kind: kind, SearchKeyword: keyword, Title: issue.Title, StartAt: at, UpdatedAt: &issue.UpdatedAt, URL: issue.HTMLURL, Status: issue.State, Detail: strings.TrimSpace(issue.Body)})
	}
	return items, nil
}
