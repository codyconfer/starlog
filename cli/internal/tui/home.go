package tui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/codyconfer/viewkit/glyph"
	"github.com/codyconfer/viewkit/layout"
	"github.com/codyconfer/viewkit/theme"
	"github.com/codyconfer/viewkit/ui"
)

type View struct{ Name, Query string }

type Item struct {
	ID, Source, Kind, Title, Detail string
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
	m.Query = m.Views[idx].Query
	m.SubmittedQuery = m.Query
	m.Cursor = 0
}
func (m Home) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.Width, m.Height = msg.Width, msg.Height
	case tea.KeyMsg:
		if m.EditingTags {
			switch msg.String() {
			case "esc":
				m.EditingTags = false
				m.TagInput = ""
			case "enter":
				if m.Cursor >= 0 && m.Cursor < len(m.Items) && m.SaveTags != nil {
					tags := []string{}
					for _, tag := range strings.Split(m.TagInput, ",") {
						if tag = strings.TrimSpace(tag); tag != "" {
							tags = append(tags, tag)
						}
					}
					if m.SaveTags(m.Items[m.Cursor].ID, tags) == nil {
						m.Items[m.Cursor].Tags = tags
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
			return m, nil
		}
		if m.SelectingFilter {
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
			}
			return m, nil
		}
		if msg.String() == "t" && m.Cursor >= 0 && m.Cursor < len(m.Items) {
			m.EditingTags = true
			m.TagInput = strings.Join(m.Items[m.Cursor].Tags, ", ")
			return m, nil
		}
		if m.QueryActive {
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
				return m, tea.Quit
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
			return m, nil
		}
		switch msg.String() {
		case "/":
			m.QueryActive = true
		case "ctrl+u":
			m.Query = ""
			m.SubmittedQuery = ""
		case "s":
			if m.SubmittedQuery != "" {
				m.SavingView = true
				m.QueryActive = true
			}
		case "q", "ctrl+c":
			return m, tea.Quit
		case "j":
			if len(m.Views) > 0 {
				m.switchView(1)
			}
		case "k":
			if len(m.Views) > 0 {
				m.switchView(-1)
			}
		case "down":
			if m.Cursor < len(m.Items)-1 {
				m.Cursor++
			}
		case "up":
			if m.Cursor > 0 {
				m.Cursor--
			}
		}
	}
	return m, nil
}

func BackgroundForPanel(panelType, info, warning, failure, success string) lipgloss.Color {
	value := info
	switch strings.ToLower(panelType) {
	case "warning":
		value = warning
	case "error", "failure":
		value = failure
	case "success":
		value = success
	}
	return lipgloss.Color(backgroundColor(value))
}

func backgroundColor(value string) string {
	if value == "" {
		return "0"
	}
	return value
}

func (m Home) View() string {
	w := m.Width
	if w < 40 {
		w = 40
	}
	base := theme.Default()
	palette := theme.Palette{Accent: lipgloss.Color("99"), Border: lipgloss.Color("99"), Muted: lipgloss.Color("241"), Text: lipgloss.Color("255"), Selected: lipgloss.Color("99"), Success: lipgloss.Color("42"), Warning: lipgloss.Color("214"), Failure: lipgloss.Color("196"), Info: lipgloss.Color("99"), Series2: lipgloss.Color("75"), Series3: lipgloss.Color("177"), Bg: base.Bg}
	scope := &ui.Scope{Theme: theme.New(palette)}
	frame := layout.NewFrame(w).WithUI(scope)
	visible := make([]Item, 0, len(m.Items))
	for _, it := range m.Items {
		text := strings.ToLower(it.Title + " " + it.Detail + " " + it.Source + " " + it.Kind)
		matches := true
		filters := append(strings.Split(m.SubmittedQuery, "\n"), m.Query)
		for _, filter := range filters {
			if filter == "" {
				continue
			}
			if !strings.Contains(text, strings.ToLower(filter)) {
				matches = false
				break
			}
		}
		if matches {
			visible = append(visible, it)
		}
	}
	timelineRows := make([]string, 0, len(visible))
	for i, it := range visible {
		selected := i == m.Cursor
		markerGlyph, rail := glyph.StatusMuted(), "│"
		if i == m.Cursor {
			markerGlyph, rail = glyph.StatusOK(), "┃"
		}
		if i == len(m.Items)-1 {
			rail = " "
		}
		accent := frame.Theme().Accent
		marker := accent.Render(glyph.Lead(markerGlyph))
		meta := accent.Render(strings.ToUpper(it.Source) + "  /  " + it.Kind)
		date := lipgloss.NewStyle().Foreground(lipgloss.Color("42")).Render(it.StartAt.Format("Jan 02"))
		timeText := frame.Theme().Dim.Render(it.StartAt.Format("15:04"))
		title := frame.Theme().Val.Bold(selected).Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render(it.Title)
		detail := frame.Theme().Dim.Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render(it.Detail + "  " + strings.Join(it.Tags, ", "))
		marker = lipgloss.NewStyle().Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render(marker)
		meta = lipgloss.NewStyle().Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render(meta)
		date = lipgloss.NewStyle().Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render(date)
		timeText = lipgloss.NewStyle().Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render(timeText)
		rail = lipgloss.NewStyle().Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render(accent.Render(rail))
		space := layout.NewSurface(2, lipgloss.Color(backgroundColor(m.InfoBackground))).Gap()
		dateSeparator := lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render("· ")
		line := marker + meta + space + dateSeparator + date + lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render(" · ") + timeText + "\n" + rail + space + title + "\n" + rail + space + detail
		timelineRows = append(timelineRows, line)
	}
	background := string(BackgroundForPanel(m.PanelType, m.InfoBackground, m.WarningBackground, m.ErrorBackground, m.SuccessBackground))
	panel := lipgloss.NewStyle().Width(w).Padding(0, 1).Background(lipgloss.Color(background))
	title := m.ViewName
	if title == "" {
		title = "Home"
	}
	header := panel.Bold(true).Foreground(lipgloss.Color("255")).Render(glyph.Rocket() + " " + title)
	queryLabel := "/ " + m.Query
	if m.SavingView {
		queryLabel = "Save view as: " + m.SaveName
	}
	if m.QueryActive {
		queryLabel += "▏"
	}
	queryLine := panel.Foreground(lipgloss.Color("255")).Render(queryLabel)
	dividerText := lipgloss.NewStyle().Foreground(lipgloss.Color("30")).Background(lipgloss.Color(background)).Render(strings.Repeat("─", max(1, w-2)))
	divider := layout.SpreadBGIn(frame.Theme(), lipgloss.Color(background), dividerText, "", w-2)
	framedDivider := layout.NewSurface(1, lipgloss.Color(background)).Gap() + divider + layout.NewSurface(1, lipgloss.Color(background)).Gap()
	surface := layout.NewSurface(w-2, lipgloss.Color(background))
	body := surface.Render(strings.Join(timelineRows, "\n"))
	body = divider + "\n" + body
	bodyLines := strings.Split(body, "\n")
	for i, line := range bodyLines {
		bodyLines[i] = layout.NewSurface(1, lipgloss.Color(background)).Gap() + line + layout.NewSurface(1, lipgloss.Color(background)).Gap()
	}
	body = strings.Join(bodyLines, "\n")
	filters := ""
	if m.SubmittedQuery != "" {
		label := lipgloss.NewStyle().Foreground(lipgloss.Color("42")).Background(lipgloss.Color(background)).Render("Filters:")
		queryParts := make([]string, 0)
		for i, filter := range strings.Split(m.SubmittedQuery, "\n") {
			if filter != "" {
				part := "[" + filter + "]"
				if m.SelectingFilter && i == m.FilterCursor {
					part = ">" + part
				}
				queryParts = append(queryParts, part)
			}
		}
		query := frame.Theme().Dim.Background(lipgloss.Color(background)).Render(strings.Join(queryParts, " "))
		filterText := label + lipgloss.NewStyle().Background(lipgloss.Color(background)).Render(" ") + query
		filterWidth := lipgloss.Width(filterText)
		if remaining := w - 6 - filterWidth; remaining > 0 {
			filterText += layout.NewSurface(remaining, lipgloss.Color(background)).Gap()
		}
		filters = layout.NewSurface(4, lipgloss.Color(background)).Gap() + filterText + layout.NewSurface(max(1, w-2-filterWidth), lipgloss.Color(background)).Gap()
	}
	legendText := "↑/k previous  •  ↓/j next  •  t edit tags  •  / filter  •  q quit"
	if m.EditingTags {
		legendText = "Tags (comma-separated): " + m.TagInput + "▏  enter save • esc cancel"
	}
	if m.QueryActive {
		legendText = "enter apply  •  esc cancel"
		if m.SubmittedQuery != "" {
			legendText = "enter apply  •  ctrl+s save view  •  esc cancel"
		}
		if m.SavingView {
			legendText = "enter save  •  esc cancel"
		}
	}
	legend := lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Render(legendText)
	legend = layout.NewSurface(1, lipgloss.Color("30")).Gap() + layout.NewSurface(w+1, lipgloss.Color("30")).Render(legend)
	edge := layout.NewSurface(w+2, lipgloss.Color(background)).Gap()
	padding := edge
	sections := []string{edge, header, framedDivider, queryLine}
	if filters != "" {
		sections = append(sections, filters)
	}
	sections = append(sections, body, padding, legend)
	return lipgloss.JoinVertical(lipgloss.Left, sections...)
}
