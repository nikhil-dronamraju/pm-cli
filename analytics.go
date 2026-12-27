package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type analyticsMode int

const (
	analyticsCalendar analyticsMode = iota
	analyticsDay
	analyticsMilestones
	analyticsTasks
)

type analyticsScope struct {
	id         int
	legacyName string
	goal       string
}

var (
	allMilestones = analyticsScope{}
	unassigned    = analyticsScope{id: -1}
)

type analyticsState struct {
	date            time.Time
	scope           analyticsScope
	mode            analyticsMode
	offset          int
	query           textinput.Model
	choice          int
	taskFilter      string
	includeArchived bool

	backScreen  screenState
	backPane    pane
	backSidebar int
	backList    int
	backDetail  int
}

type dailyCompletion struct {
	scope     analyticsScope
	milestone string
	goal      string
	name      string
}

type scopeActivity struct {
	label       string
	days        map[int][]dailyCompletion
	total       int
	latest      time.Time
	dailyCounts map[time.Time]int
}

func monthStart(date time.Time) time.Time {
	return time.Date(date.Year(), date.Month(), 1, 0, 0, 0, 0, date.Location())
}

func daysInMonth(date time.Time) int {
	return monthStart(date).AddDate(0, 1, -1).Day()
}

func (m model) analyticsMonth(date time.Time) map[analyticsScope]*scopeActivity {
	includeArchived := m.analytics.includeArchived
	month := map[analyticsScope]*scopeActivity{}
	addScope := func(scope analyticsScope, label string) *scopeActivity {
		if month[scope] == nil {
			month[scope] = &scopeActivity{label: label, days: map[int][]dailyCompletion{}}
		}
		return month[scope]
	}
	overallLabel := "Active milestones & goals"
	if includeArchived {
		overallLabel = "All milestones & goals"
	}
	overall := addScope(allMilestones, overallLabel)
	idsByName := map[string][]int{}
	activeMilestones := map[int]bool{}
	for _, item := range m.data.Milestones {
		idsByName[item.Name] = append(idsByName[item.Name], item.ID)
		activeMilestones[item.ID] = !item.Completed
	}
	for _, item := range m.data.Milestones {
		if item.Completed && !includeArchived {
			continue
		}
		label := item.Name
		if len(idsByName[item.Name]) > 1 {
			label = fmt.Sprintf("%s (#%d)", item.Name, item.ID)
		}
		if item.Completed {
			label += " (completed)"
		}
		addScope(analyticsScope{id: item.ID}, label)
	}

	type goalActivity struct {
		scope  analyticsScope
		active bool
	}
	goalsByID := map[int]goalActivity{}
	activeGoalPaths := map[analyticsScope]bool{}
	for _, item := range m.data.Goals {
		milestoneScope := analyticsScope{id: item.MilestoneID}
		path := m.goalPath(item)
		active, milestoneExists := activeMilestones[item.MilestoneID]
		if milestoneExists {
			path = path[1:]
		} else if item.MilestoneID == 0 {
			milestoneScope = unassigned
			active = true
		}
		for parent := &item; active && parent != nil; parent = m.findGoal(parent.ParentGoalID) {
			active = !parent.Completed
		}
		scope := milestoneScope
		scope.goal = strings.Join(path, " / ")
		goalsByID[item.ID] = goalActivity{scope: scope, active: active}
		activeGoalPaths[scope] = activeGoalPaths[scope] || active
		if !active && !includeArchived {
			continue
		}
		activity := month[milestoneScope]
		if milestoneScope == unassigned {
			activity = addScope(unassigned, "Unassigned")
		}
		if activity != nil {
			addScope(scope, activity.label+" / "+scope.goal)
		}
	}

	taskFilter := strings.ToLower(m.analytics.taskFilter)
	seen := map[completionKey]bool{}
	for _, event := range m.data.CompletionEvents {
		day, err := time.ParseInLocation(time.DateOnly, event.Date, date.Location())
		key := completionKey{event.TodoID, event.Date}
		if err != nil || seen[key] {
			continue
		}
		seen[key] = true
		scope := analyticsScope{id: event.MilestoneID}
		label := event.Milestone
		if scope.id == 0 {
			if ids := idsByName[label]; label != "" && len(ids) == 1 {
				scope.id = ids[0]
			} else if label != "" {
				scope.legacyName = label
			} else {
				scope, label = unassigned, "Unassigned"
			}
		} else if label == "" {
			label = fmt.Sprintf("Milestone #%d", scope.id)
		}
		if !includeArchived && scope != unassigned && !activeMilestones[scope.id] {
			continue
		}
		goal := strings.TrimPrefix(event.GoalPath, event.Milestone+" / ")
		if event.GoalID != 0 {
			currentGoal := goalsByID[event.GoalID]
			if !includeArchived && !currentGoal.active {
				continue
			}
			currentMilestone := currentGoal.scope
			currentMilestone.goal = ""
			if currentGoal.scope.goal != "" && currentMilestone == scope {
				goal = currentGoal.scope.goal
			}
		} else if goal != "" && !includeArchived {
			atGoal := scope
			atGoal.goal = goal
			if !activeGoalPaths[atGoal] {
				continue
			}
		}
		if scope != unassigned {
			label += " (archived)"
		}
		activity := addScope(scope, label)
		summaries := []*scopeActivity{overall, activity}
		for path := goal; path != ""; {
			atGoal := scope
			atGoal.goal = path
			if includeArchived || activeGoalPaths[atGoal] {
				summaries = append(summaries, addScope(atGoal, activity.label+" / "+path))
			}
			last := strings.LastIndex(path, " / ")
			if last < 0 {
				break
			}
			path = path[:last]
		}
		inMonth := day.Year() == date.Year() && day.Month() == date.Month()
		entry := dailyCompletion{
			scope:     scope,
			milestone: activity.label,
			goal:      goal,
			name:      event.TodoName,
		}
		if entry.name == "" {
			entry.name = fmt.Sprintf("Task #%d", event.TodoID)
		}
		if !strings.Contains(strings.ToLower(entry.name), taskFilter) {
			continue
		}
		if scope.id > 0 {
			if activity.dailyCounts == nil {
				activity.dailyCounts = map[time.Time]int{}
			}
			activity.dailyCounts[day]++
		}
		for _, summary := range summaries {
			if day.After(summary.latest) {
				summary.latest = day
			}
			if inMonth {
				summary.days[day.Day()] = append(summary.days[day.Day()], entry)
				summary.total++
			}
		}
	}
	return month
}

func (m model) analyticsChoices(month map[analyticsScope]*scopeActivity, query string) []analyticsScope {
	query = strings.ToLower(strings.TrimSpace(query))
	choices := []analyticsScope{}
	for scope, activity := range month {
		if strings.Contains(strings.ToLower(activity.label), query) {
			choices = append(choices, scope)
		}
	}
	slices.SortFunc(choices, func(a, b analyticsScope) int {
		switch {
		case a == b:
			return 0
		case a == allMilestones:
			return -1
		case b == allMilestones:
			return 1
		}
		if c := cmp.Compare(strings.ToLower(month[a].label), strings.ToLower(month[b].label)); c != 0 {
			return c
		}
		if c := cmp.Compare(a.id, b.id); c != 0 {
			return c
		}
		return cmp.Or(cmp.Compare(a.legacyName, b.legacyName), cmp.Compare(a.goal, b.goal))
	})
	return choices
}

func (m *model) openAnalytics(now time.Time) {
	m.analytics = analyticsState{
		date:        now,
		backScreen:  m.screen,
		backPane:    m.activePane,
		backSidebar: m.sidebarIdx,
		backList:    m.listIdx,
		backDetail:  m.detailScroll,
	}
	m.setScreen(screenState{kind: screenAnalytics}, false)
}

func (m *model) closeAnalytics() {
	back := m.analytics
	m.setScreen(back.backScreen, false)
	m.activePane, m.sidebarIdx = back.backPane, back.backSidebar
	m.listIdx, m.detailScroll = back.backList, back.backDetail
}

func (m model) updateAnalytics(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.analytics.mode == analyticsMilestones {
		return m.updateAnalyticsPicker(msg)
	}
	if m.analytics.mode == analyticsTasks {
		return m.updateAnalyticsTaskFilter(msg)
	}
	switch msg.String() {
	case "a", "A", "C", "q", "Q", "ctrl+c", "p", "P", " ", "r", "R", "n", "N", "z", "Z", "ctrl+z":
		return m.updateBrowse(msg)
	}
	if m.analytics.mode == analyticsDay {
		m.updateAnalyticsDay(msg.String())
		return m, nil
	}

	state := &m.analytics
	switch msg.String() {
	case "esc", "y", "Y":
		m.closeAnalytics()
	case "left", "h":
		state.date = state.date.AddDate(0, 0, -1)
	case "right", "l":
		state.date = state.date.AddDate(0, 0, 1)
	case "up", "k":
		state.date = state.date.AddDate(0, 0, -7)
	case "down", "j":
		state.date = state.date.AddDate(0, 0, 7)
	case "[", "]":
		delta := 1
		if msg.String() == "[" {
			delta = -1
		}
		target := monthStart(state.date).AddDate(0, delta, 0)
		state.date = target.AddDate(0, 0, min(state.date.Day(), daysInMonth(target))-1)
	case "t":
		state.date = time.Now()
	case "f":
		if item := m.analyticsMilestone(); item.ID != 0 && !item.Completed {
			m.startForm(formMilestoneTarget, item.ID)
			return m, textinput.Blink
		}
	case "i", "I":
		state.includeArchived = !state.includeArchived
		if !state.includeArchived && m.analyticsMonth(state.date)[state.scope] == nil {
			state.scope = allMilestones
		}
	case "end":
		activity := m.analyticsMonth(state.date)[state.scope]
		if activity != nil && !activity.latest.IsZero() {
			state.date = activity.latest
		}
	case "enter":
		state.mode, state.offset = analyticsDay, 0
	case "m", "M", "tab":
		state.mode = analyticsMilestones
		state.query = newThemedTextInput()
		state.query.Placeholder = "Search milestones and goals"
		state.query.Prompt = "/ "
		state.choice = max(0, slices.Index(m.analyticsChoices(m.analyticsMonth(state.date), ""), state.scope))
		return m, state.query.Focus()
	case "/":
		state.mode = analyticsTasks
		state.query = newThemedTextInput()
		state.query.Prompt = "/ "
		state.query.Placeholder = "Type a task name"
		state.query.SetValue(state.taskFilter)
		return m, state.query.Focus()
	}
	return m, nil
}

func (m model) updateAnalyticsTaskFilter(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	state := &m.analytics
	switch msg.String() {
	case "ctrl+c":
		return m.updateBrowse(msg)
	case "esc":
		state.mode = analyticsCalendar
	case "enter":
		state.taskFilter = strings.TrimSpace(state.query.Value())
		state.mode = analyticsCalendar
	default:
		var cmd tea.Cmd
		state.query, cmd = state.query.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m model) updateAnalyticsPicker(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	state := &m.analytics
	switch msg.String() {
	case "ctrl+c":
		return m.updateBrowse(msg)
	case "esc":
		state.mode = analyticsCalendar
	case "up", "down", "pgup", "pgdown", "enter":
		choices := m.analyticsChoices(m.analyticsMonth(state.date), state.query.Value())
		delta := map[string]int{"up": -1, "down": 1, "pgup": -8, "pgdown": 8}
		state.choice = clampInt(state.choice+delta[msg.String()], 0, len(choices)-1)
		if msg.String() == "enter" && len(choices) > 0 {
			state.scope, state.mode = choices[state.choice], analyticsCalendar
		}
	default:
		before := state.query.Value()
		var cmd tea.Cmd
		state.query, cmd = state.query.Update(msg)
		if before != state.query.Value() {
			state.choice = 0
		}
		return m, cmd
	}
	return m, nil
}

func (m *model) updateAnalyticsDay(key string) {
	state := &m.analytics
	switch key {
	case "esc", "enter", "y", "Y", "backspace":
		state.mode = analyticsCalendar
		return
	case "left", "h", "right", "l":
		delta := 1
		if key == "left" || key == "h" {
			delta = -1
		}
		state.date = state.date.AddDate(0, 0, delta)
		state.offset = 0
		return
	}
	width, height, _ := m.analyticsDimensions()
	activity := m.analyticsMonth(state.date)[state.scope]
	bodyHeight := m.analyticsDayBodyHeight(height)
	limit := maxScrollOffset(len(m.analyticsDayLines(width, activity)), bodyHeight)
	state.offset = clampInt(state.offset, 0, limit)
	switch key {
	case "up", "k":
		state.offset--
	case "down", "j":
		state.offset++
	case "pgup":
		state.offset -= max(1, bodyHeight-1)
	case "pgdown":
		state.offset += max(1, bodyHeight-1)
	case "g", "home":
		state.offset = 0
	case "G", "end":
		state.offset = limit
	}
	state.offset = clampInt(state.offset, 0, limit)
}
