package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestAnalyticsKeyboardFlow(t *testing.T) {
	date := time.Date(2026, time.November, 12, 0, 0, 0, 0, time.Local)
	m := model{
		width: 80, height: 24, activePane: paneSidebar,
		data: plannerData{
			Milestones: []milestone{{ID: 1, Name: "Health"}, {ID: 2, Name: "Work"}},
			Goals:      []goal{{ID: 3, MilestoneID: 1, Name: "Lose 5 pounds"}},
		},
	}
	for _, day := range []int{1, 2, 4, 5, 6, 8, 9, 10, 11, 12} {
		m.data.CompletionEvents = append(m.data.CompletionEvents, completionEvent{
			TodoID: 25, TodoName: "Workout", MilestoneID: 1, Milestone: "Health",
			GoalPath: "Health / Lose 5 pounds", Date: fmt.Sprintf("2026-11-%02d", day),
		})
	}
	for i := 1; i < 30; i++ {
		m.data.CompletionEvents = append(m.data.CompletionEvents, completionEvent{
			TodoID: 30 + i, TodoName: fmt.Sprintf("Task %02d", i), MilestoneID: 1, Milestone: "Health",
			GoalPath: "Health / Lose 5 pounds", Date: date.Format(time.DateOnly),
		})
	}
	m.data.CompletionEvents = append(m.data.CompletionEvents, completionEvent{
		TodoID: 90, TodoName: "Other milestone", MilestoneID: 2, Milestone: "Work", Date: "2026-11-12",
	}, completionEvent{TodoID: 91, TodoName: "Unassigned task", Date: "2026-11-13"})
	m.normalize()

	press := func(kind tea.KeyType, input string) {
		t.Helper()
		next, _ := m.Update(tea.KeyMsg{Type: kind, Runes: []rune(input)})
		m = next.(model)
	}
	viewContains := func(want string) {
		t.Helper()
		if view := ansi.Strip(m.View()); !strings.Contains(view, want) {
			t.Fatalf("view missing %q:\n%s", want, view)
		}
	}

	press(tea.KeyRunes, "y")
	if m.screen.kind != screenAnalytics {
		t.Fatal("y did not open analytics from the sidebar")
	}
	m.analytics.date = date
	viewContains("[12]")
	viewContains("31 done")
	press(tea.KeyRunes, "m")
	press(tea.KeyRunes, "lose")
	press(tea.KeyEnter, "")
	viewContains("Health / Lose 5 pounds")
	viewContains("10 active days")
	viewContains("[12]")
	viewContains("30 done")
	press(tea.KeyEnter, "")
	viewContains("30 tasks completed")
	viewContains("Task 01")
	press(tea.KeyPgDown, "")
	viewContains("Task 29")
	viewContains("Workout")
	press(tea.KeyEsc, "")
	press(tea.KeyRunes, "/")
	press(tea.KeyRunes, "workout")
	press(tea.KeyEnter, "")
	viewContains("10 active days  ·  10 completions")
	viewContains("[12]")
	viewContains("1 task completed")
	press(tea.KeyLeft, "")
	viewContains("[11]")
	press(tea.KeyRunes, "[")
	viewContains("October 2026")
	viewContains("0 active days")
	press(tea.KeyEnd, "")
	viewContains("[12]")
	press(tea.KeyEsc, "")
	if m.screen.kind != screenAll || m.activePane != paneSidebar {
		t.Fatal("Esc did not restore the planner screen and pane")
	}

	// Moving past Analytics in the normal sidebar must still reach milestones.
	m.sidebarIdx = 1
	press(tea.KeyDown, "")
	if m.screen.kind == screenAnalytics {
		t.Fatal("highlighting Analytics captured the sidebar")
	}
	press(tea.KeyDown, "")
	if m.screen.kind != screenMilestone {
		t.Fatal("could not move past Analytics to a milestone")
	}
}

func TestAnalyticsHistorySurvivesReopenAndDelete(t *testing.T) {
	m := model{
		dataPath:   filepath.Join(t.TempDir(), "planner.json"),
		activePane: paneList,
		data: plannerData{
			Milestones: []milestone{{ID: 1, Name: "Health"}, {ID: 2, Name: "Health"}},
			Todos: []todo{
				{ID: 10, MilestoneID: 1, Name: "Existing workout", Completed: true, CompletedAt: "2026-11-01"},
				{ID: 11, MilestoneID: 2, Name: "New workout"},
			},
			CompletionEvents: []completionEvent{{TodoID: 10, MilestoneID: 1, Milestone: "Health", Date: "2026-10-01"}},
		},
	}
	m.normalize()
	for i := 0; i < 3; i++ { // Complete, reopen, complete again on the same date.
		screen := screenAll
		if i == 1 {
			screen = screenCompleted
		}
		m.setScreen(screenState{kind: screen}, false)
		m.selectTodo(11)
		if err := m.toggleCompletion(); err != nil {
			t.Fatal(err)
		}
	}
	m.setScreen(screenState{kind: screenCompleted}, false)
	m.selectTodo(11)
	if err := m.deleteTarget(); err != nil {
		t.Fatal(err)
	}
	m.data.Milestones[1].Name = "Training"
	if err := m.save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadData(m.dataPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.CompletionEvents) != 3 {
		t.Fatalf("got %d events, want three distinct task/dates", len(loaded.CompletionEvents))
	}
	for i, want := range []string{"Existing workout", "Existing workout", "New workout"} {
		if got := loaded.CompletionEvents[i].TodoName; got != want {
			t.Errorf("event %d task name = %q, want %q", i, got, want)
		}
	}
	m.data = loaded
	today := time.Now()
	activity := m.analyticsMonth(today)[analyticsScope{id: 2}]
	if got := activity.days[today.Day()]; activity.label != "Training" || len(got) != 1 || got[0].name != "New workout" {
		t.Fatalf("missing history under the renamed milestone: %+v", activity)
	}
}

func TestAnalyticsReadsLegacyMilestoneIDs(t *testing.T) {
	var data plannerData
	err := json.Unmarshal([]byte(`{
		"milestones": [{"id":1,"name":"Health"},{"id":2,"name":"Health"}],
		"completion_events": [
			{"todo_id":8,"MilestoneID":2,"milestone":"Health","date":"2026-11-12"},
			{"todo_id":9,"milestone_id":1,"milestone":"Health","date":"2026-11-12"}
		]
	}`), &data)
	if err != nil {
		t.Fatal(err)
	}
	m := model{data: data}
	month := m.analyticsMonth(time.Date(2026, time.November, 1, 0, 0, 0, 0, time.Local))
	for _, id := range []int{1, 2} {
		if got := month[analyticsScope{id: id}].total; got != 1 {
			t.Errorf("milestone %d has %d completions, want 1", id, got)
		}
	}
}

func TestAnalyticsHidesArchivedProgressUntilIncluded(t *testing.T) {
	date := time.Date(2026, time.November, 12, 0, 0, 0, 0, time.Local)
	m := model{
		width: 80, height: 24,
		data: plannerData{
			Milestones: []milestone{
				{ID: 1, Name: "Health"},
				{ID: 2, Name: "Old project", Completed: true},
			},
			Goals: []goal{
				{ID: 3, MilestoneID: 1, Name: "Active goal"},
				{ID: 4, MilestoneID: 1, Name: "Finished goal", Completed: true},
				{ID: 5, MilestoneID: 1, ParentGoalID: 4, Name: "Child goal"},
			},
			CompletionEvents: []completionEvent{
				{TodoID: 10, MilestoneID: 1, Milestone: "Health", GoalID: 3, GoalPath: "Health / Previous goal name", TodoName: "Workout", Date: "2026-11-12"},
				{TodoID: 11, MilestoneID: 1, Milestone: "Health", GoalPath: "Health / Finished goal", TodoName: "Finished goal task", Date: "2026-11-12"},
				{TodoID: 12, MilestoneID: 1, Milestone: "Health", GoalID: 5, GoalPath: "Health / Finished goal / Child goal", TodoName: "Child goal task", Date: "2026-11-12"},
				{TodoID: 13, MilestoneID: 2, Milestone: "Old project", TodoName: "Completed milestone task", Date: "2026-11-12"},
				{TodoID: 14, MilestoneID: 6, Milestone: "Removed project", TodoName: "Archived milestone task", Date: "2026-11-12"},
				{TodoID: 15, MilestoneID: 1, Milestone: "Health", GoalPath: "Health / Removed goal", TodoName: "Archived goal task", Date: "2026-11-12"},
				{TodoID: 16, TodoName: "Standalone task", Date: "2026-11-12"},
			},
		},
	}
	m.openAnalytics(date)
	active := m.analyticsMonth(date)
	if got := active[allMilestones].total; got != 2 {
		t.Fatalf("active calendar counts %d tasks, want one active-goal task and one standalone task", got)
	}
	if got := active[analyticsScope{id: 1, goal: "Active goal"}].total; got != 1 {
		t.Fatalf("renamed active goal counts %d tasks, want 1", got)
	}
	for _, hidden := range []analyticsScope{
		{id: 2}, {id: 6}, {id: 1, goal: "Finished goal"}, {id: 1, goal: "Finished goal / Child goal"}, {id: 1, goal: "Removed goal"},
	} {
		if active[hidden] != nil {
			t.Errorf("inactive scope appears in the active picker: %+v", hidden)
		}
	}

	toggle := func() {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("i")})
		m = next.(model)
	}
	toggle()
	withHistory := m.analyticsMonth(date)
	if got := withHistory[allMilestones].total; got != 7 {
		t.Fatalf("calendar including archived progress counts %d tasks, want 7", got)
	}
	m.analytics.scope = analyticsScope{id: 2}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "Old project (completed)") || !strings.Contains(view, "i hide archived") {
		t.Fatalf("completed milestone filter is unavailable with history enabled:\n%s", view)
	}
	toggle()
	if m.analytics.scope != allMilestones || m.analytics.includeArchived {
		t.Fatal("hiding archived progress did not return to the active calendar")
	}
}

func TestAnalyticsFitsNarrowTerminal(t *testing.T) {
	date := time.Date(2026, time.November, 12, 0, 0, 0, 0, time.Local)
	m := model{width: 40, height: 14}
	m.openAnalytics(date)
	view := m.View()
	if lipgloss.Width(view) > m.width || lipgloss.Height(view) > m.height {
		t.Fatalf("analytics exceeds terminal dimensions: %dx%d", lipgloss.Width(view), lipgloss.Height(view))
	}
	for _, want := range []string{"> Thu 12", "Enter tasks", "m milestones/goals"} {
		if !strings.Contains(ansi.Strip(view), want) {
			t.Errorf("narrow analytics missing %q:\n%s", want, view)
		}
	}
}

func TestAnalyticsGridAlignsDatesAndCountsInSixWeekMonth(t *testing.T) {
	date := time.Date(2026, time.August, 30, 0, 0, 0, 0, time.Local)
	m := model{width: 80, height: 22}
	m.openAnalytics(date)
	m.analytics.taskFilter = "Workout"
	for i := 1; i <= 30; i++ {
		m.data.CompletionEvents = append(m.data.CompletionEvents,
			completionEvent{TodoID: i, TodoName: "Workout", Date: "2026-08-30"})
	}
	view := ansi.Strip(m.View())
	if lipgloss.Width(view) > m.width || lipgloss.Height(view) > m.height {
		t.Fatalf("six-week calendar exceeds terminal dimensions:\n%s", view)
	}
	if !strings.Contains(view, "Sat") || !strings.Contains(view, "Esc planner") {
		t.Fatalf("expected to see the full calendar and controls:\n%s", view)
	}
	lines := strings.Split(view, "\n")
	for i, line := range lines[:len(lines)-1] {
		if day := strings.Index(line, "[30]"); day >= 0 {
			count := strings.Index(lines[i+1], "30 done")
			centerDifference := (2*count + len("30 done")) - (2*day + len("[30]"))
			if count < 0 || centerDifference < -1 || centerDifference > 1 {
				t.Fatalf("completion count missing or out of column beneath the date:\n%s", view)
			}
			return
		}
	}
	t.Fatalf("no selected day in calendar:\n%s", view)
}
