package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestMilestoneProgressShortcutAndDailyTarget(t *testing.T) {
	m := model{
		dataPath: filepath.Join(t.TempDir(), "planner.json"),
		width:    80, height: 24, activePane: paneList,
		data: plannerData{
			Milestones: []milestone{{ID: 1, Name: "Fitness"}, {ID: 2, Name: "Study"}},
			Goals:      []goal{{ID: 3, MilestoneID: 1, Name: "Workouts"}},
			Todos: []todo{
				{ID: 4, MilestoneID: 1, Name: "Pack gym bag"},
				{ID: 5, MilestoneID: 1, Name: "Stretch"},
			},
			CompletionEvents: []completionEvent{
				{TodoID: 8, MilestoneID: 1, Milestone: "Fitness", TodoName: "Run", Date: todayDateString()},
				{TodoID: 9, MilestoneID: 2, Milestone: "Study", TodoName: "Read chapter", Date: todayDateString()},
			},
		},
	}
	m.normalize()
	m.setScreen(screenState{kind: screenMilestone, milestoneID: 1}, false)
	m.selectTodo(5)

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

	viewContains("Today 1/1")
	viewContains("y progress")
	press(tea.KeyRunes, "y")
	if m.analytics.scope != (analyticsScope{id: 1}) {
		t.Fatal("y did not open the active milestone's analytics")
	}
	viewContains("Today 1/1  ·  Streak 1d  ·  Best 1d")
	viewContains("1 done ✓")
	press(tea.KeyRunes, "f")
	viewContains("Daily target  ·  Fitness")
	press(tea.KeyRunes, "0")
	press(tea.KeyEnter, "")
	viewContains("enter a positive whole number")
	press(tea.KeyBackspace, "")
	press(tea.KeyRunes, "2")
	press(tea.KeyEnter, "")
	viewContains("Today 1/2  ·  Streak 0d  ·  Best 0d")
	saved, err := loadData(m.dataPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Milestones[0].DailyTarget != 2 || saved.Milestones[1].DailyTarget != 0 {
		t.Fatalf("daily target was not saved to Fitness alone: %+v", saved.Milestones)
	}
	press(tea.KeyEsc, "")
	if selected, ok := m.selectedItem(); m.screen.kind != screenMilestone || !ok || selected.id != 5 {
		t.Fatal("Esc did not return to the selected milestone task")
	}
	viewContains("Today 1/2")
	press(tea.KeyRunes, "Y")
	if m.analytics.scope != allMilestones {
		t.Fatal("Y did not open the overview")
	}
}

func TestMilestoneStreakUsesConsecutiveLocalTargetDays(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	activity := scopeActivity{dailyCounts: map[time.Time]int{}}
	for text, count := range map[string]int{
		"2026-10-28": 1, // Under target.
		"2026-10-29": 2, "2026-10-30": 4, "2026-10-31": 2, "2026-11-01": 2,
		"2026-11-02": 1, "2026-11-04": 2,
	} {
		day, err := time.ParseInLocation(time.DateOnly, text, loc)
		if err != nil {
			t.Fatal(err)
		}
		activity.dailyCounts[day] = count
	}
	now := time.Date(2026, time.November, 2, 12, 0, 0, 0, loc)
	if got := activity.streak(now, 2); got != (milestoneStreak{today: 1, current: 4, best: 4}) {
		t.Fatalf("running streak across month and DST boundary = %+v", got)
	}
	if got := activity.streak(now.AddDate(0, 0, 1), 2); got != (milestoneStreak{today: 0, current: 0, best: 4}) {
		t.Fatalf("streak after a missed day = %+v", got)
	}
}
