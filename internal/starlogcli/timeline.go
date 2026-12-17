package starlogcli

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/codyconfer/starlog/internal/config"
	"github.com/codyconfer/starlog/internal/timeline"
	"github.com/codyconfer/starlog/internal/tui"
	"github.com/codyconfer/starlog/plugins/connectors"
	"github.com/go-keyring/keyring"
)

func tagCommand(ctx context.Context, stdout io.Writer, args []string) error {
	store, err := openStore("")
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()

	id := args[0]
	if len(args) > 1 {
		return store.SetTags(ctx, id, args[1:])
	}
	tags, err := store.Tags(ctx, id)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(stdout, strings.Join(tags, ", "))
	return nil
}

func runTimeline(ctx context.Context, stdout, stderr io.Writer, cfg config.Config, days int, refresh bool) error {
	registry, err := homeRegistry(cfg)
	if err != nil {
		return err
	}
	store, err := openStore(cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()

	now := time.Now()
	from, to := now.Add(-time.Duration(days)*24*time.Hour), now
	if refresh {
		if err := store.Sync(ctx, registry, from, to); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(stdout, "Timeline refreshed")
		return nil
	}
	if err := store.Sync(ctx, registry, now.Add(-48*time.Hour), now.Add(48*time.Hour)); err != nil {
		_, _ = fmt.Fprintln(stderr, "sync warning:", err)
	}
	home, err := loadHome(ctx, store, cfg, from, to)
	if err != nil {
		return err
	}
	_, err = tea.NewProgram(home, tea.WithOutput(stdout)).Run()
	return err
}

func homeRegistry(cfg config.Config) (*timeline.Registry, error) {
	registry := &timeline.Registry{}
	if cfg.GrafanaGCXEnabled {
		if err := registry.Register(connectors.NewGCX(cfg.GrafanaGCXContext, strings.Fields(cfg.GrafanaAlertArgs), strings.Fields(cfg.GrafanaIncidentArgs))); err != nil {
			return nil, err
		}
	}
	if cfg.GitHubUser != "" {
		token, err := exec.Command("gh", "auth", "token").Output()
		if err != nil || strings.TrimSpace(string(token)) == "" {
			return nil, fmt.Errorf("github is configured but gh authentication is unavailable; run `gh auth login`")
		}
		if err := registry.Register(connectors.NewGitHub(strings.TrimSpace(string(token)), cfg.GitHubUser)); err != nil {
			return nil, err
		}
	}
	if cfg.SlackListsListID != "" {
		token, err := keyring.Get(connectorKeyringService, "slack-lists-bot-token")
		if err != nil {
			return nil, fmt.Errorf("slack lists is configured but the bot token is unavailable: %w", err)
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
		token, err := keyring.Get(connectorKeyringService, "google-calendar-access-token")
		if err != nil {
			return nil, fmt.Errorf("google calendar is configured but its access token is unavailable: %w", err)
		}
		calendar, err := connectors.NewGoogleCalendar(cfg.GoogleCalendarID, string(token))
		if err != nil {
			return nil, err
		}
		if err := registry.Register(calendar); err != nil {
			return nil, err
		}
	}
	if cfg.GoogleTasksListID != "" {
		token := ""
		if stored, err := keyring.Get(connectorKeyringService, "google-tasks-access-token"); err == nil {
			token = string(stored)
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

func loadHome(ctx context.Context, store *timeline.SQLiteStore, cfg config.Config, from, to time.Time) (tui.Home, error) {
	items, err := store.Read(ctx, from, to)
	if err != nil {
		return tui.Home{}, err
	}
	uiItems := make([]tui.Item, 0, len(items))
	for _, item := range items {
		comments, err := store.Comments(ctx, item.ID)
		if err != nil {
			return tui.Home{}, err
		}
		uiComments := make([]tui.Comment, 0, len(comments))
		for _, comment := range comments {
			uiComments = append(uiComments, tui.Comment{ID: comment.ID, Text: comment.Text})
		}
		uiItems = append(uiItems, tui.Item{
			ID: item.ID, Source: item.Source, Kind: item.Kind, SearchKeyword: item.SearchKeyword,
			Title: item.Title, Detail: item.Detail, StartAt: item.StartAt, Tags: item.Tags, Comments: uiComments,
		})
	}
	savedViews, err := store.Views(ctx)
	if err != nil {
		return tui.Home{}, err
	}
	const homeView = "Home"
	views := make([]tui.View, 0, len(savedViews)+1)
	views = append(views, tui.View{Name: homeView})
	for _, v := range savedViews {
		views = append(views, tui.View{Name: v.Name, Query: v.Query})
	}
	return tui.Home{
		Items: uiItems, Width: 80, Views: views, ViewName: homeView,
		SaveTags: func(id string, tags []string) error { return store.SetTags(ctx, id, tags) },
		AddComment: func(id, text string) (tui.Comment, error) {
			comment, err := store.AddComment(ctx, id, text)
			return tui.Comment{ID: comment.ID, Text: comment.Text}, err
		},
		EditComment: func(id, commentID, text string) error {
			return store.EditComment(ctx, id, commentID, text)
		},
		DeleteComment: func(id, commentID string) error {
			return store.DeleteComment(ctx, id, commentID)
		},
		SaveView: func(name, query string) error {
			return store.SaveView(ctx, timeline.View{Name: name, Query: query})
		},
		InfoBackground: cfg.InfoBackground, WarningBackground: cfg.WarningBackground,
		ErrorBackground: cfg.ErrorBackground, SuccessBackground: cfg.SuccessBackground,
		PanelType: "info",
	}, nil
}

func openStore(path string) (*timeline.SQLiteStore, error) {
	path, err := config.ResolveDatabasePath(path)
	if err != nil {
		return nil, err
	}
	return timeline.OpenSQLite(path)
}
