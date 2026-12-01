package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/codyconfer/starlog/cli/internal/config"
	"github.com/codyconfer/starlog/cli/internal/timeline"
	"github.com/codyconfer/starlog/cli/internal/tui"
	"github.com/codyconfer/starlog/cli/plugins/connectors"
)

func tagCommand(ctx context.Context, stdout io.Writer, args []string) error {
	store, err := openStore("")
	if err != nil {
		return err
	}
	defer store.Close()

	id := args[0]
	if len(args) > 1 {
		return store.SetTags(ctx, id, args[1:])
	}
	tags, err := store.Tags(ctx, id)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, strings.Join(tags, ", "))
	return nil
}

func runTimeline(ctx context.Context, stdout, stderr io.Writer, cfg config.Config, days int, refresh bool) error {
	registry := connectors.DemoRegistry(time.Now())
	store, err := openStore(cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer store.Close()

	now := time.Now()
	from, to := now.Add(-time.Duration(days)*24*time.Hour), now
	if refresh {
		if err := store.Sync(ctx, registry, from, to); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "Timeline refreshed")
		return nil
	}
	if err := store.Sync(ctx, registry, now.Add(-48*time.Hour), now.Add(48*time.Hour)); err != nil {
		fmt.Fprintln(stderr, "sync warning:", err)
	}
	home, err := loadHome(ctx, store, cfg, from, to)
	if err != nil {
		return err
	}
	_, err = tea.NewProgram(home, tea.WithOutput(stdout)).Run()
	return err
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
