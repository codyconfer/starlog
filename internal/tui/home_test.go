package tui

import (
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestEntryDetailsAndCommentEditing(t *testing.T) {
	m := Home{Items: []Item{{ID: "entry", Title: "Details", Comments: []Comment{{ID: "comment", Text: "old"}}}}}
	press := func(key tea.KeyMsg) {
		t.Helper()
		next, _ := m.Update(key)
		m = next.(Home)
	}
	press(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.DetailOpen || !strings.Contains(m.View(), "Comments") || !strings.Contains(m.View(), "old") {
		t.Fatal("enter did not open an entry details page with its comments")
	}
	press(tea.KeyMsg{Type: tea.KeyEsc})
	if m.DetailOpen {
		t.Fatal("escape did not return to the timeline")
	}
}

func TestTimelineFilters(t *testing.T) {
	items := []Item{
		{Kind: "ISSUE", SearchKeyword: "issue", Title: "Timeline schema"},
		{Kind: "PULL REQUEST", SearchKeyword: "pr", Title: "Timeline schema", Detail: "needs review"},
		{Kind: "PULL REQUEST", SearchKeyword: "pr", Title: "Fix rendering"},
		{Title: "Timeline schema (no keyword)"},
		{SearchKeyword: "custom-type", Detail: "Status: pending"},
	}
	for _, tt := range []struct {
		name, submitted, query string
		want                   []int
	}{
		{"plain text", "", "TIMELINE schema", []int{0, 1, 3}},
		{"type and text", "", "PR: timeline schema", []int{1}},
		{"type only", "pr:", "", []int{1, 2}},
		{"unknown type", "unknown:", "", []int{}},
		{"connector-defined type", "", "custom-type:status: pending", []int{4}},
		{"stacked filters", "pr:\nreview", "timeline", []int{1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := Home{Items: items, SubmittedQuery: tt.submitted, Query: tt.query}
			if got := m.visibleItemIndices(); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("visible indices = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestKeywordFilterInputAndSelection(t *testing.T) {
	var taggedID string
	m := Home{
		Items: []Item{
			{ID: "issue", SearchKeyword: "issue", Title: "Timeline issue"},
			{ID: "pr", SearchKeyword: "pr", Title: "Timeline PR", Tags: []string{"review"}},
		},
		SaveTags: func(id string, _ []string) error {
			taggedID = id
			return nil
		},
	}
	press := func(key tea.KeyMsg) {
		t.Helper()
		next, _ := m.Update(key)
		m = next.(Home)
	}
	press(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	for _, r := range "pr:timeline" {
		press(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	press(tea.KeyMsg{Type: tea.KeyEnter})
	if m.SubmittedQuery != "pr:timeline" || m.Query != "" || m.QueryActive {
		t.Fatalf("filter not submitted: submitted=%q, input=%q, active=%t", m.SubmittedQuery, m.Query, m.QueryActive)
	}
	press(tea.KeyMsg{Type: tea.KeyDown})
	if m.Cursor != 0 {
		t.Fatalf("cursor moved past filtered rows: %d", m.Cursor)
	}
	press(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'t'}})
	if !m.EditingTags || m.TagInput != "review" {
		t.Fatalf("tag editor did not open on the PR: %q", m.TagInput)
	}
	press(tea.KeyMsg{Type: tea.KeyEnter})
	if taggedID != "pr" {
		t.Fatalf("tagged %q, want PR", taggedID)
	}

	m.Views = []View{{Name: "PRs", Query: "pr:\nTimeline"}}
	m.switchView(1)
	if got := m.visibleItemIndices(); !reflect.DeepEqual(got, []int{1}) {
		t.Fatalf("saved view visible indices = %v, want [1]", got)
	}
}
