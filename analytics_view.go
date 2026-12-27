package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	analyticsPickerChrome = 4
)

func (m model) analyticsDimensions() (int, int, lipgloss.Style) {
	width, height := m.width, m.height
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}
	style := appStyle
	if width < 56 || height < 16 {
		style = style.Padding(0)
	}
	return width - style.GetHorizontalFrameSize(), height - style.GetVerticalFrameSize(), style
}

func (m model) renderAnalytics() string {
	width, height, style := m.analyticsDimensions()
	month := m.analyticsMonth(m.analytics.date)
	activity := month[m.analytics.scope]
	if activity == nil {
		activity = month[allMilestones]
	}
	var lines []string
	switch m.analytics.mode {
	case analyticsDay:
		lines = m.renderAnalyticsDay(width, height, activity)
	case analyticsMilestones:
		lines = m.renderAnalyticsPicker(width, height, month)
	case analyticsTasks:
		query := m.analytics.query
		query.Width = max(1, width-3)
		lines = []string{
			titleStyle.Render("Filter by task name"),
			query.View(),
			mutedStyle.Render("Enter apply   Esc cancel   Empty text clears the filter"),
		}
	default:
		lines = m.renderAnalyticsCalendar(width, height, activity)
	}
	return style.Render(strings.Join(truncateLines(lines[:min(len(lines), height)], width), "\n"))
}

func (m model) renderAnalyticsCalendar(width, height int, activity *scopeActivity) []string {
	date := m.analytics.date
	lines := []string{
		titleStyle.Render(date.Format("January 2006")) + mutedStyle.Render("  ·  Analytics"),
		headerStyle.Render(activity.label),
		fmt.Sprintf("%s  ·  %s", analyticsCount(len(activity.days), "active day"), analyticsCount(activity.total, "completion")),
	}
	if m.analytics.taskFilter != "" {
		lines = append(lines, mutedStyle.Render(fmt.Sprintf("Task contains %q", m.analytics.taskFilter)))
	}
	target := 0
	canEditTarget := false
	if item := m.analyticsMilestone(); item.ID != 0 && m.analytics.taskFilter == "" {
		target = item.completionTarget()
		canEditTarget = !item.Completed
		streak := activity.streak(time.Now().In(date.Location()), target)
		summary := fmt.Sprintf("Today %d/%d  ·  Streak %dd  ·  Best %dd", streak.today, target, streak.current, streak.best)
		if canEditTarget && width >= 62 {
			summary += "   f target"
		}
		if lipgloss.Width(summary)+len("   ✓ target met") <= width {
			summary += "   ✓ target met"
		}
		lines = append(lines, highlightStyle.Render(summary))
	}
	footer := []string{
		headerStyle.Render(date.Format("Mon, Jan 2")) + fmt.Sprintf("  ·  %s completed", analyticsCount(len(activity.days[date.Day()]), "task")),
	}
	archiveHint := "i show archived"
	if m.analytics.includeArchived {
		archiveHint = "i hide archived"
	}
	if width >= 62 {
		footer = append(footer,
			mutedStyle.Render("Enter tasks   m milestones/goals   / task filter   Esc planner"),
			mutedStyle.Render("Arrows days  [ ] months  "+archiveHint+"  t today  End latest"),
		)
	} else {
		firstHint := "Enter tasks   m milestones/goals"
		if canEditTarget {
			firstHint = "Enter tasks   m scope   f target"
		}
		footer = append(footer,
			mutedStyle.Render(firstHint),
			mutedStyle.Render(archiveHint+"   / filter   Esc"),
			mutedStyle.Render("Arrows days   [ ] months   End latest"),
		)
	}
	gridHeight := max(0, height-len(lines)-len(footer))
	grid := m.analyticsGrid(width, gridHeight, activity, target)
	if len(grid) > 0 {
		spare := gridHeight - len(grid)
		if spare >= 2 {
			lines = append(lines, "")
		}
		lines = append(lines, grid...)
		if spare >= 1 {
			lines = append(lines, "")
		}
	}
	return append(lines, footer...)
}

func (m model) analyticsGrid(width, height int, activity *scopeActivity, target int) []string {
	date := m.analytics.date
	start := monthStart(date)
	first := int(start.Weekday())
	days := daysInMonth(date)
	weeks := (first + days + 6) / 7
	maxCount := 0
	for _, tasks := range activity.days {
		maxCount = max(maxCount, len(tasks))
	}
	countWidth := len(strconv.Itoa(maxCount))
	minCellWidth := max(4, countWidth) // Room for selection brackets and exact counts.
	gridHeight := 1 + weeks*2
	if width < 7*minCellWidth+6 || height < gridHeight {
		agenda := make([]string, 0, days)
		for day := 1; day <= days; day++ {
			label := start.AddDate(0, 0, day-1).Format("Mon 02")
			count := len(activity.days[day])
			line := fmt.Sprintf("  %s    %d completed", label, count)
			if target > 0 && count >= target {
				line += " ✓"
			}
			if day == date.Day() {
				line = activeRowStyle.Render("> " + line[2:])
			}
			agenda = append(agenda, line)
		}
		agendaHeight := height - min(2, max(0, height-3))
		return viewportLines(agenda, 0, date.Day()-1, agendaHeight, width+2)
	}

	cellWidth := min(max(11, minCellWidth), (width-6)/7)
	center := func(value string) string {
		diff := cellWidth - lipgloss.Width(value)
		return strings.Repeat(" ", diff/2) + value + strings.Repeat(" ", diff-diff/2)
	}
	weekdays := []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	for i, weekday := range weekdays {
		weekdays[i] = center(weekday)
	}
	lines := []string{mutedStyle.Render(strings.Join(weekdays, " "))}
	spare := height - gridHeight
	if spare >= 3 {
		rule := strings.TrimSuffix(strings.Repeat(strings.Repeat("─", cellWidth)+" ", 7), " ")
		lines = append(lines, mutedStyle.Render(rule))
	}
	for week := 0; week < weeks; week++ {
		dates, counts := make([]string, 7), make([]string, 7)
		for col := range dates {
			day := week*7 + col - first + 1
			counts[col] = center("")
			if day < 1 || day > days {
				dates[col] = center("")
				continue
			}
			count := len(activity.days[day])
			label := fmt.Sprintf("%d", day)
			total := ""
			if count > 0 {
				total = strconv.Itoa(count)
				if len(total)+len(" done") <= cellWidth {
					total += " done"
				}
				if target > 0 && count >= target {
					if lipgloss.Width(total+" ✓") <= cellWidth {
						total += " ✓"
					} else if number := strconv.Itoa(count); lipgloss.Width(number+"✓") <= cellWidth {
						total = number + "✓"
					}
				}
			}
			switch {
			case day == date.Day():
				dates[col] = activeRowStyle.Render(center("[" + label + "]"))
				counts[col] = activeRowStyle.Render(center(total))
			case count > 0:
				dates[col] = headerStyle.Render(center(label))
				counts[col] = successStyle.Render(center(total))
			default:
				dates[col] = mutedStyle.Render(center(label))
			}
		}
		lines = append(lines, strings.Join(dates, " "), strings.Join(counts, " "))
		if week < weeks-1 && spare >= weeks+2 {
			lines = append(lines, "")
		}
	}
	return lines
}

func (m model) renderMilestoneTarget() string {
	width, height, style := m.analyticsDimensions()
	item := m.mustMilestone(m.form.target)
	input := m.form.inputs[0]
	input.Width = min(input.Width, max(1, width-3))
	lines := []string{
		titleStyle.Render("Daily target  ·  " + item.Name),
		headerStyle.Render(fmt.Sprintf("Completed tasks per day (currently %d)", item.completionTarget())),
		input.View(),
		mutedStyle.Render("Enter save   Esc cancel"),
	}
	if m.status != "" {
		lines = append(lines, warnStyle.Render(m.status))
	}
	lines = append(lines, mutedStyle.Render("Streaks use this target across your completion history."))
	return style.Render(strings.Join(truncateLines(lines[:min(len(lines), height)], width), "\n"))
}

func (m model) renderAnalyticsPicker(width, height int, month map[analyticsScope]*scopeActivity) []string {
	state := m.analytics
	choices := m.analyticsChoices(month, state.query.Value())
	query := state.query
	query.Width = max(1, width-3)
	lines := []string{titleStyle.Render("Milestones & goals  ·  " + state.date.Format("January 2006")), query.View()}
	rows := make([]string, 0, len(choices))
	selected := clampInt(state.choice, 0, len(choices)-1)
	for i, scope := range choices {
		activity := month[scope]
		stats := fmt.Sprintf("%s  ·  %d done", analyticsCount(len(activity.days), "day"), activity.total)
		nameWidth := max(1, width-lipgloss.Width(stats)-4)
		name := lipgloss.NewStyle().Width(nameWidth).Render(ansi.Truncate(activity.label, nameWidth, "…"))
		row := name + "  " + stats
		if i == selected {
			rows = append(rows, activeRowStyle.Render("> "+row))
		} else {
			rows = append(rows, "  "+row)
		}
	}
	if len(rows) == 0 {
		rows = []string{mutedStyle.Render("No matching milestones or goals.")}
	}
	lines = append(lines, viewportLines(rows, 0, selected, max(1, height-analyticsPickerChrome), width+2)...)
	return append(lines, "", mutedStyle.Render("↑/↓ move   Enter select   Esc cancel"))
}

func (m model) renderAnalyticsDay(width, height int, activity *scopeActivity) []string {
	date := m.analytics.date
	lines := []string{
		titleStyle.Render(date.Format("Monday, January 2, 2006")),
		fmt.Sprintf("%s completed", analyticsCount(len(activity.days[date.Day()]), "task")) + mutedStyle.Render("  ·  "+activity.label),
	}
	if m.analytics.taskFilter != "" {
		lines = append(lines, mutedStyle.Render(fmt.Sprintf("Task contains %q", m.analytics.taskFilter)))
	}
	lines = append(lines, "")
	body := m.analyticsDayLines(width, activity)
	lines = append(lines, viewportLines(body, m.analytics.offset, -1, m.analyticsDayBodyHeight(height), width+2)...)
	hint := "Esc calendar   ↑/↓ scroll   ←/→ day"
	if width >= 54 {
		hint += "   PgUp/PgDn page"
	}
	return append(lines, "", mutedStyle.Render(hint))
}

func (m model) analyticsDayBodyHeight(height int) int {
	chrome := 5
	if m.analytics.taskFilter != "" {
		chrome++
	}
	return max(1, height-chrome)
}

func (m model) analyticsDayLines(width int, activity *scopeActivity) []string {
	tasks := slices.Clone(activity.days[m.analytics.date.Day()])
	if len(tasks) == 0 {
		return []string{mutedStyle.Render("No tasks completed on this date.")}
	}
	slices.SortFunc(tasks, func(a, b dailyCompletion) int {
		return cmp.Or(
			cmp.Compare(a.milestone, b.milestone),
			cmp.Compare(a.scope.id, b.scope.id),
			cmp.Compare(a.scope.legacyName, b.scope.legacyName),
			cmp.Compare(a.goal, b.goal),
			cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name)),
		)
	})
	var lines []string
	for i, task := range tasks {
		if i == 0 || task.scope != tasks[i-1].scope || task.goal != tasks[i-1].goal {
			if i > 0 {
				lines = append(lines, "")
			}
			label := task.milestone
			if task.goal != "" {
				label += "  /  " + task.goal
			} else if task.scope != unassigned {
				label += "  /  Direct tasks"
			}
			for _, part := range strings.Split(ansi.Wrap(label, width, ""), "\n") {
				lines = append(lines, headerStyle.Render(part))
			}
		}
		parts := strings.Split(ansi.Wrap(task.name, max(1, width-2), ""), "\n")
		lines = append(lines, "• "+parts[0])
		for _, part := range parts[1:] {
			lines = append(lines, "  "+part)
		}
	}
	return lines
}

func analyticsCount(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}
