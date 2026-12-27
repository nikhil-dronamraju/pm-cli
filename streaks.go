package main

import (
	"slices"
	"time"
)

type milestoneStreak struct {
	today   int
	current int
	best    int
}

func (item milestone) completionTarget() int {
	return max(1, item.DailyTarget)
}

func (m model) browsingMilestone() milestone {
	switch m.screen.kind {
	case screenMilestone:
		return m.mustMilestone(m.screen.milestoneID)
	case screenGoal:
		return m.mustMilestone(m.mustGoal(m.screen.goalID).MilestoneID)
	default:
		return milestone{}
	}
}

func (m model) analyticsMilestone() milestone {
	if m.analytics.scope.id <= 0 || m.analytics.scope.goal != "" {
		return milestone{}
	}
	return m.mustMilestone(m.analytics.scope.id)
}

func (activity *scopeActivity) streak(now time.Time, target int) milestoneStreak {
	if activity == nil {
		return milestoneStreak{}
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	result := milestoneStreak{today: activity.dailyCounts[today]}
	hitDays := make([]time.Time, 0, len(activity.dailyCounts))
	for day, count := range activity.dailyCounts {
		if count >= target && !day.After(today) {
			hitDays = append(hitDays, day)
		}
	}
	slices.SortFunc(hitDays, time.Time.Compare)
	var previous time.Time
	run := 0
	for _, day := range hitDays {
		if !day.Equal(previous.AddDate(0, 0, 1)) {
			run = 0
		}
		run++
		result.best = max(result.best, run)
		previous = day
	}
	if !previous.Before(today.AddDate(0, 0, -1)) {
		result.current = run
	}
	return result
}
