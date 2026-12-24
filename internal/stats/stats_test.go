package stats

import (
	"testing"
	"time"

	"example.com/easywords/internal/domain"
)

func logAt(t time.Time, newCard bool) domain.ReviewLog {
	return domain.ReviewLog{CardID: "c", RatedAt: t, NewCard: newCard}
}

func TestTodayCountsLocalDay(t *testing.T) {
	now := time.Date(2026, 3, 10, 15, 0, 0, 0, time.UTC)
	logs := []domain.ReviewLog{
		logAt(time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC), true),
		logAt(time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC), false),
		logAt(time.Date(2026, 3, 9, 23, 0, 0, 0, time.UTC), true), // 昨天
	}
	reviews, newLearned, wrong := Today(logs, now)
	if reviews != 1 {
		t.Fatalf("reviews = %d, want 1 (新学不计入复习)", reviews)
	}
	if newLearned != 1 {
		t.Fatalf("newLearned = %d, want 1", newLearned)
	}
	if wrong != 0 {
		t.Fatalf("wrong = %d, want 0", wrong)
	}
}

func TestTodayExcludesTomorrow(t *testing.T) {
	now := time.Date(2026, 3, 10, 15, 0, 0, 0, time.UTC)
	logs := []domain.ReviewLog{logAt(time.Date(2026, 3, 11, 1, 0, 0, 0, time.UTC), true)}
	if r, n, w := Today(logs, now); r != 0 || n != 0 || w != 0 {
		t.Fatalf("tomorrow's log leaked into today: %d/%d/%d", r, n, w)
	}
}

func TestStreakConsecutive(t *testing.T) {
	now := time.Date(2026, 3, 10, 15, 0, 0, 0, time.UTC)
	a := func(day int) domain.ReviewLog {
		return logAt(time.Date(2026, 3, day, 10, 0, 0, 0, time.UTC), false)
	}
	if got := Streak([]domain.ReviewLog{a(10), a(9), a(8)}, now); got != 3 {
		t.Fatalf("streak = %d, want 3", got)
	}
	// 断档：8、9 有，10 无 → 以昨天结尾算 2。
	if got := Streak([]domain.ReviewLog{a(8), a(9)}, now); got != 2 {
		t.Fatalf("streak = %d, want 2 (ending yesterday)", got)
	}
	// 中间缺口打断：10、8 有，9 无 → 只有 1。
	if got := Streak([]domain.ReviewLog{a(10), a(8)}, now); got != 1 {
		t.Fatalf("streak = %d, want 1", got)
	}
	if got := Streak(nil, now); got != 0 {
		t.Fatalf("empty streak = %d, want 0", got)
	}
}

func TestStreakSameDayManyLogsCountsOnce(t *testing.T) {
	now := time.Date(2026, 3, 10, 15, 0, 0, 0, time.UTC)
	logs := []domain.ReviewLog{
		logAt(time.Date(2026, 3, 10, 8, 0, 0, 0, time.UTC), false),
		logAt(time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC), false),
		logAt(time.Date(2026, 3, 10, 10, 0, 0, 0, time.UTC), false),
	}
	if got := Streak(logs, now); got != 1 {
		t.Fatalf("streak = %d, want 1 (one day)", got)
	}
}

func TestWrongSetFollowsLatestRating(t *testing.T) {
	now := time.Date(2026, 3, 10, 15, 0, 0, 0, time.UTC)
	logs := []domain.ReviewLog{
		{CardID: "a", RatedAt: now.Add(-3 * time.Hour), Rating: domain.Good},
		{CardID: "b", RatedAt: now.Add(-2 * time.Hour), Rating: domain.Again},
		// a 后来又答错 → 进错题本
		{CardID: "a", RatedAt: now.Add(-time.Hour), Rating: domain.Again},
		// c 错后答对 → 不在错题本
		{CardID: "c", RatedAt: now.Add(-4 * time.Hour), Rating: domain.Again},
		{CardID: "c", RatedAt: now.Add(-30 * time.Minute), Rating: domain.Good},
	}
	ws := WrongSet(logs)
	if !ws["a"] || !ws["b"] {
		t.Fatalf("wrong set = %v, want a and b", ws)
	}
	if ws["c"] {
		t.Fatal("c answered wrong then right should leave the notebook")
	}
}

func TestWrongSetEmpty(t *testing.T) {
	if len(WrongSet(nil)) != 0 {
		t.Fatal("no logs -> empty wrong set")
	}
}

func TestDailyCountsBuckets(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	logs := []domain.ReviewLog{
		{CardID: "a", RatedAt: now, Rating: domain.Good, NewCard: true},
		{CardID: "b", RatedAt: now, Rating: domain.Good},
		{CardID: "c", RatedAt: now.AddDate(0, 0, -2), Rating: domain.Again, NewCard: true},
		{CardID: "d", RatedAt: now.AddDate(0, 0, -10), Rating: domain.Good}, // 超出窗口
	}
	days := DailyCounts(logs, now, 3) // 3/8,3/9,3/10
	if len(days) != 3 {
		t.Fatalf("days = %d, want 3", len(days))
	}
	if days[2].Reviews != 2 || days[2].New != 1 {
		t.Fatalf("today = %+v, want 2 reviews 1 new", days[2])
	}
	if days[0].Reviews != 1 || days[0].New != 1 {
		t.Fatalf("day-2 = %+v, want 1 review 1 new", days[0])
	}
	if days[1].Reviews != 0 {
		t.Fatalf("day-1 = %+v, want 0", days[1])
	}
}

func TestTodayAndDailyCountsErrors(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	logs := []domain.ReviewLog{
		{CardID: "a", RatedAt: now, Rating: domain.Again, NewCard: true},
		{CardID: "b", RatedAt: now, Rating: domain.Good},
		{CardID: "c", RatedAt: now, Rating: domain.Again},
	}
	if r, n, w := Today(logs, now); r != 2 || n != 1 || w != 2 {
		t.Fatalf("Today = %d/%d/%d, want 2/1/2", r, n, w)
	}
	days := DailyCounts(logs, now, 1)
	if len(days) != 1 || days[0].Reviews != 3 || days[0].New != 1 || days[0].Wrong != 2 {
		t.Fatalf("DailyCounts = %+v, want 3 reviews 1 new 2 wrong", days)
	}
}

func TestAccuracyRoundsAndClamps(t *testing.T) {
	cases := []struct{ correct, total, want int }{
		{0, 0, 0}, {0, 5, 0}, {5, 5, 100}, {1, 3, 33}, {2, 3, 67},
		{3, 4, 75}, {7, 8, 88}, {9, 9, 100}, {-1, 5, 0}, {9, 5, 100},
	}
	for _, c := range cases {
		if got := Accuracy(c.correct, c.total); got != c.want {
			t.Errorf("Accuracy(%d, %d) = %d, want %d", c.correct, c.total, got, c.want)
		}
	}
}
