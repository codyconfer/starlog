package tui

import (
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type View struct{ Name, Query string }

type Item struct {
	ID, Source, Kind, Title, Detail string
	SearchKeyword                   string
	Tags                            []string
	StartAt                         time.Time
}
type Home struct {
	Items                                                                 []Item
	Cursor, Width, Height                                                 int
	InfoBackground, WarningBackground, ErrorBackground, SuccessBackground string
	PanelType                                                             string
	Query                                                                 string
	SubmittedQuery                                                        string
	QueryActive                                                           bool
	ViewName, SaveName                                                    string
	Views                                                                 []View
	SavingView                                                            bool
	SelectingFilter                                                       bool
	FilterCursor                                                          int
	SaveView                                                              func(name, query string) error
	SaveTags                                                              func(id string, tags []string) error
	EditingTags                                                           bool
	TagInput                                                              string
}

func (m Home) Init() tea.Cmd { return nil }

var keywordPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

type queryFilter struct {
	keyword string
	text    string
}

func parseFilter(raw string) queryFilter {
	text := strings.ToLower(strings.TrimSpace(raw))
	prefix, rest, found := strings.Cut(text, ":")
	if found && keywordPattern.MatchString(prefix) {
		return queryFilter{keyword: prefix, text: strings.TrimSpace(rest)}
	}
	return queryFilter{text: text}
}

func (m Home) visibleItemIndices() []int {
	var filters []queryFilter
	for _, raw := range append(strings.Split(m.SubmittedQuery, "\n"), m.Query) {
		if filter := parseFilter(raw); filter != (queryFilter{}) {
			filters = append(filters, filter)
		}
	}
	visible := make([]int, 0, len(m.Items))
items:
	for i, item := range m.Items {
		if len(filters) > 0 {
			text := strings.ToLower(item.Title + " " + item.Detail + " " + item.Source + " " + item.Kind)
			for _, filter := range filters {
				if (filter.keyword != "" && !strings.EqualFold(filter.keyword, item.SearchKeyword)) || !strings.Contains(text, filter.text) {
					continue items
				}
			}
		}
		visible = append(visible, i)
	}
	return visible
}

func (m *Home) selectedItem() *Item {
	visible := m.visibleItemIndices()
	if m.Cursor < 0 || m.Cursor >= len(visible) {
		return nil
	}
	return &m.Items[visible[m.Cursor]]
}

func (m *Home) switchView(delta int) {
	idx := -1
	for i, view := range m.Views {
		if view.Name == m.ViewName {
			idx = i
			break
		}
	}
	idx = (idx + delta + len(m.Views)) % len(m.Views)
	m.ViewName = m.Views[idx].Name
	m.Query = ""
	m.SubmittedQuery = m.Views[idx].Query
	m.Cursor = 0
}

func (m *Home) updateTagEdit(msg tea.KeyMsg) {
	switch msg.String() {
	case "esc":
		m.EditingTags = false
		m.TagInput = ""
	case "enter":
		if item := m.selectedItem(); item != nil && m.SaveTags != nil {
			tags := []string{}
			for _, tag := range strings.Split(m.TagInput, ",") {
				if tag = strings.TrimSpace(tag); tag != "" {
					tags = append(tags, tag)
				}
			}
			if m.SaveTags(item.ID, tags) == nil {
				item.Tags = tags
			}
		}
		m.EditingTags = false
	default:
		if msg.String() == "backspace" {
			if len(m.TagInput) > 0 {
				m.TagInput = m.TagInput[:len(m.TagInput)-1]
			}
		} else if len(msg.String()) == 1 {
			m.TagInput += msg.String()
		}
	}
}

func (m *Home) updateFilterSelection(msg tea.KeyMsg) {
	filters := strings.Split(m.SubmittedQuery, "\n")
	switch msg.String() {
	case "esc", "/":
		m.SelectingFilter = false
	case "up", "k":
		if m.FilterCursor > 0 {
			m.FilterCursor--
		}
	case "down", "j":
		if m.FilterCursor < len(filters)-1 {
			m.FilterCursor++
		}
	case "enter":
		if m.FilterCursor >= 0 && m.FilterCursor < len(filters) {
			filters = append(filters[:m.FilterCursor], filters[m.FilterCursor+1:]...)
			m.SubmittedQuery = strings.Join(filters, "\n")
			if m.FilterCursor >= len(filters) {
				m.FilterCursor = max(0, len(filters)-1)
			}
		}
		m.SelectingFilter = false
		m.Cursor = 0
	}
}

func (m *Home) updateQueryInput(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "/":
		if m.SubmittedQuery != "" {
			m.SelectingFilter = true
			m.FilterCursor = 0
		}
	case "ctrl+s":
		if m.SubmittedQuery != "" {
			m.SavingView = true
			m.SaveName = ""
		}
	case "enter":
		if m.SavingView {
			if m.SaveView != nil && m.SaveName != "" {
				if m.SaveView(m.SaveName, m.SubmittedQuery) == nil {
					m.Views = append(m.Views, View{Name: m.SaveName, Query: m.SubmittedQuery})
					m.ViewName = m.SaveName
				}
			}
			m.SavingView = false
			m.SaveName = ""
		} else {
			if strings.TrimSpace(m.Query) != "" {
				if m.SubmittedQuery != "" {
					m.SubmittedQuery += "\n"
				}
				m.SubmittedQuery += strings.TrimSpace(m.Query)
			}
			m.Query = ""
			m.QueryActive = false
		}
	case "esc":
		m.QueryActive = false
	case "backspace":
		if m.SavingView {
			if len(m.SaveName) > 0 {
				m.SaveName = m.SaveName[:len(m.SaveName)-1]
			}
		} else if len(m.Query) > 0 {
			m.Query = m.Query[:len(m.Query)-1]
		}
	case "ctrl+c":
		return tea.Quit
	default:
		if len(msg.String()) == 1 {
			if m.SavingView {
				m.SaveName += msg.String()
			} else {
				m.Query += msg.String()
			}
		}
	}
	m.Cursor = 0
	return nil
}

func (m *Home) updateNavigation(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "/":
		m.QueryActive = true
	case "ctrl+u":
		m.Query = ""
		m.SubmittedQuery = ""
		m.Cursor = 0
	case "s":
		if m.SubmittedQuery != "" {
			m.SavingView = true
			m.QueryActive = true
		}
	case "q", "ctrl+c":
		return tea.Quit
	case "j":
		if len(m.Views) > 0 {
			m.switchView(1)
		}
	case "k":
		if len(m.Views) > 0 {
			m.switchView(-1)
		}
	case "down":
		if m.Cursor < len(m.visibleItemIndices())-1 {
			m.Cursor++
		}
	case "up":
		if m.Cursor > 0 {
			m.Cursor--
		}
	}
	return nil
}

func (m Home) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.Width, m.Height = msg.Width, msg.Height
	case tea.KeyMsg:
		if m.EditingTags {
			m.updateTagEdit(msg)
			return m, nil
		}
		if m.SelectingFilter {
			m.updateFilterSelection(msg)
			return m, nil
		}
		if m.QueryActive {
			cmd := m.updateQueryInput(msg)
			return m, cmd
		}
		if msg.String() == "t" {
			if item := m.selectedItem(); item != nil {
				m.EditingTags = true
				m.TagInput = strings.Join(item.Tags, ", ")
			}
			return m, nil
		}
		return m, m.updateNavigation(msg)
	}
	return m, nil
}
