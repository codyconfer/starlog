package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/codyconfer/viewkit/glyph"
	"github.com/codyconfer/viewkit/layout"
	"github.com/codyconfer/viewkit/theme"
	"github.com/codyconfer/viewkit/ui"
)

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

func (m Home) detailView() string {
	w := max(40, m.Width)
	item := m.selectedItem()
	if item == nil {
		return "No entry selected\n\nesc back"
	}
	var b strings.Builder
	b.WriteString(item.Title + "\n")
	b.WriteString(item.Source + " / " + item.Kind + "  •  " + item.StartAt.Format("Jan 02, 2006 15:04") + "\n\n")
	if item.Detail != "" {
		b.WriteString(item.Detail + "\n\n")
	}
	tags := "(none)"
	if len(item.Tags) > 0 {
		tags = strings.Join(item.Tags, ", ")
	}
	b.WriteString("Tags\n" + tags + "\n\nComments\n")
	if len(item.Comments) == 0 {
		b.WriteString("No comments\n")
	} else {
		for i, comment := range item.Comments {
			prefix := "• "
			if m.SelectingComment && i == m.CommentCursor {
				prefix = "> "
			}
			b.WriteString(prefix + comment.Text + "\n")
		}
	}
	legend := "t edit tags  •  c add comment  •  e manage comments  •  esc back"
	if m.EditingTags {
		legend = "Tags (comma-separated): " + m.TagInput + "▏  enter save • esc cancel"
	}
	if m.AddingComment || m.EditingComment {
		label := "Add comment: "
		if m.EditingComment {
			label = "Edit comment: "
		}
		legend = label + m.CommentInput + "▏  enter save • esc cancel"
	}
	if m.SelectingComment {
		legend = "↑/k ↓/j select  •  enter edit  •  d delete  •  esc close"
	}
	return lipgloss.NewStyle().Width(w).Padding(1, 2).Render(b.String()) + "\n" + legend
}

func (m Home) View() string {
	if m.DetailOpen {
		return m.detailView()
	}
	w := m.Width
	if w < 40 {
		w = 40
	}
	base := theme.Default()
	palette := theme.Palette{Accent: lipgloss.Color("99"), Border: lipgloss.Color("99"), Muted: lipgloss.Color("241"), Text: lipgloss.Color("255"), Selected: lipgloss.Color("99"), Success: lipgloss.Color("42"), Warning: lipgloss.Color("214"), Failure: lipgloss.Color("196"), Info: lipgloss.Color("99"), Series2: lipgloss.Color("75"), Series3: lipgloss.Color("177"), Bg: base.Bg}
	scope := &ui.Scope{Theme: theme.New(palette)}
	frame := layout.NewFrame(w).WithUI(scope)
	visible := m.visibleItemIndices()
	timelineRows := make([]string, 0, len(visible))
	for i, index := range visible {
		it := m.Items[index]
		selected := i == m.Cursor
		markerGlyph, rail := glyph.StatusMuted(), "│"
		if i == m.Cursor {
			markerGlyph, rail = glyph.StatusOK(), "┃"
		}
		if i == len(visible)-1 {
			rail = " "
		}
		accent := frame.Theme().Accent
		marker := accent.Render(glyph.Lead(markerGlyph))
		meta := accent.Render(strings.ToUpper(it.Source) + "  /  " + it.Kind)
		date := lipgloss.NewStyle().Foreground(lipgloss.Color("42")).Render(it.StartAt.Format("Jan 02"))
		timeText := frame.Theme().Dim.Render(it.StartAt.Format("15:04"))
		title := frame.Theme().Val.Bold(selected).Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render(it.Title)
		detailText := it.Detail
		if strings.EqualFold(it.Kind, "pull request") || strings.EqualFold(it.Kind, "pull_request") || strings.EqualFold(it.Kind, "pr") {
			detailText = ""
		}
		if len(it.Tags) > 0 {
			if detailText != "" {
				detailText += "  "
			}
			detailText += strings.Join(it.Tags, ", ")
		}
		detail := frame.Theme().Dim.Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render(detailText)
		marker = lipgloss.NewStyle().Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render(marker)
		meta = lipgloss.NewStyle().Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render(meta)
		date = lipgloss.NewStyle().Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render(date)
		timeText = lipgloss.NewStyle().Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render(timeText)
		rail = lipgloss.NewStyle().Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render(accent.Render(rail))
		space := layout.NewSurface(2, lipgloss.Color(backgroundColor(m.InfoBackground))).Gap()
		dateSeparator := lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render("· ")
		line := marker + meta + space + dateSeparator + date + lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Background(lipgloss.Color(backgroundColor(m.InfoBackground))).Render(" · ") + timeText + "\n" + rail + space + title + "\n" + rail + space + detail
		for commentIndex, comment := range it.Comments {
			prefix := "  • "
			if m.SelectingComment && selected && commentIndex == m.CommentCursor {
				prefix = "  > "
			}
			line += "\n" + rail + space + frame.Theme().Dim.Render(prefix+comment.Text)
		}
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
	bodyLines = strings.Split(body, "\n")
	bodyHeight := max(1, m.Height-8)
	maxScroll := max(0, len(bodyLines)-bodyHeight)
	scroll := min(max(0, m.Scroll), maxScroll)
	end := min(len(bodyLines), scroll+bodyHeight)
	body = strings.Join(bodyLines[scroll:end], "\n")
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
	legendText := "↑/k previous  •  ↓/j next  •  enter details  •  / filter  •  q quit"
	if m.DetailOpen {
		legendText = "t edit tags  •  c add comment  •  e manage comments  •  esc back"
	}
	if m.EditingTags {
		legendText = "Tags (comma-separated): " + m.TagInput + "▏  enter save • esc cancel"
	}
	if m.AddingComment || m.EditingComment {
		label := "Add comment: "
		if m.EditingComment {
			label = "Edit comment: "
		}
		legendText = label + m.CommentInput + "▏  enter save • esc cancel"
	}
	if m.SelectingComment {
		legendText = "↑/k ↓/j select  •  enter edit  •  d delete  •  esc close"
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
