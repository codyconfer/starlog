package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/codyconfer/starlog/cli/internal/config"
	"github.com/codyconfer/starlog/cli/internal/timeline"
	"github.com/codyconfer/starlog/cli/internal/tui"
	"github.com/codyconfer/starlog/cli/plugins/connectors"
)

func main() {
	days := flag.Int("days", 3, "show timeline entries from the last N days")
	flag.Parse()
	args := flag.Args()
	if len(args) > 0 {
		var command func([]string) error
		switch args[0] {
		case "replicate":
			command = replicateCommand
		case "actions":
			command = actionsCommand
		case "connect":
			command = connectCommand
		case "register":
			command = registerCommand
		}
		if command != nil {
			if err := command(args[1:]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		}
	}
	if len(args) > 0 && strings.EqualFold(args[0], "tag") {
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: starlog tag <item-id> [tag ...]")
			os.Exit(2)
		}
		store, err := openStore("")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer store.Close()
		if len(args) == 2 {
			tags, err := store.Tags(context.Background(), args[1])
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Println(strings.Join(tags, ", "))
			return
		}
		if err := store.SetTags(context.Background(), args[1], args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	refresh := len(args) > 0 && strings.EqualFold(args[0], "refresh")
	if *days < 1 {
		fmt.Fprintln(os.Stderr, "days must be at least 1")
		os.Exit(2)
	}
	cfg, err := config.Load("")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	registry := connectors.DemoRegistry(time.Now())
	store, err := openStore(cfg.DatabasePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer store.Close()
	now := time.Now()
	from, to := now.Add(-time.Duration(*days)*24*time.Hour), now
	if refresh {
		if err := store.Sync(context.Background(), registry, from, to); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("Timeline refreshed")
		return
	}
	syncFrom, syncTo := now.Add(-48*time.Hour), now.Add(48*time.Hour)
	if err := store.Sync(context.Background(), registry, syncFrom, syncTo); err != nil {
		fmt.Fprintln(os.Stderr, "sync warning:", err)
	}
	items, err := store.Read(context.Background(), from, to)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	uiItems := make([]tui.Item, 0, len(items))
	for _, item := range items {
		comments, err := store.Comments(context.Background(), item.ID)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		uiComments := make([]tui.Comment, 0, len(comments))
		for _, comment := range comments {
			uiComments = append(uiComments, tui.Comment{ID: comment.ID, Text: comment.Text})
		}
		uiItems = append(uiItems, tui.Item{ID: item.ID, Source: item.Source, Kind: item.Kind, SearchKeyword: item.SearchKeyword, Title: item.Title, Detail: item.Detail, StartAt: item.StartAt, Tags: item.Tags, Comments: uiComments})
	}
	savedViews, err := store.Views(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	views := make([]tui.View, 0, len(savedViews)+1)
	views = append(views, tui.View{Name: "Home"})
	for _, v := range savedViews {
		views = append(views, tui.View{Name: v.Name, Query: v.Query})
	}
	p := tea.NewProgram(tui.Home{
		Items: uiItems, Width: 80, Views: views, ViewName: "Home",
		SaveTags: func(id string, tags []string) error { return store.SetTags(context.Background(), id, tags) },
		AddComment: func(id, text string) (tui.Comment, error) {
			comment, err := store.AddComment(context.Background(), id, text)
			return tui.Comment{ID: comment.ID, Text: comment.Text}, err
		},
		EditComment: func(id, commentID, text string) error {
			return store.EditComment(context.Background(), id, commentID, text)
		},
		DeleteComment: func(id, commentID string) error {
			return store.DeleteComment(context.Background(), id, commentID)
		},
		SaveView: func(name, query string) error {
			return store.SaveView(context.Background(), timeline.View{Name: name, Query: query})
		},
		InfoBackground: cfg.InfoBackground, WarningBackground: cfg.WarningBackground,
		ErrorBackground: cfg.ErrorBackground, SuccessBackground: cfg.SuccessBackground,
		PanelType: "info",
	})
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func openStore(path string) (*timeline.SQLiteStore, error) {
	if path == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		path = dir + string(os.PathSeparator) + "starlog" + string(os.PathSeparator) + "timeline.db"
		if err := os.MkdirAll(dir+string(os.PathSeparator)+"starlog", 0700); err != nil {
			return nil, err
		}
	}
	return timeline.OpenSQLite(path)
}
