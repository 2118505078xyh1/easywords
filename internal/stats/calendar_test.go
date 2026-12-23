package stats

import (
	"testing"
	"time"

	"example.com/easywords/internal/domain"
)

func TestCalendarThreeMonthsNewestFirst(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	ms := Calendar(nil, now, 3)
	if len(ms) != 3 {
		t.Fatalf("months = %d, want 3", len(ms))
	}
	if ms[0].Mon != time.June || ms[1].Mon != time.May || ms[2].Mon != time.April {
		t.Fatalf("month order = %v %v %v, want Jun May Apr", ms[0].Mon, ms[1].Mon, ms[2].Mon)
	}
}

func TestCalendarDaysAndCounts(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	logs := []domain.ReviewLog{
		{CardID: "a", RatedAt: time.Date(2026, 6, 3, 9, 0, 0, 0, time.UTC), NewCard: true, Rating: domain.Good},
		{CardID: "b", RatedAt: time.Date(2026, 6, 3, 10, 0, 0, 0, time.UTC), Rating: domain.Again},
		{CardID: "c", RatedAt: time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC), NewCard: true},
		{CardID: "d", RatedAt: time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)}, // 窗口外
	}
	ms := Calendar(logs, now, 3)

	// 六月：找 6 月 3 日那格。
	june := ms[0]
	var d3 *Day
	dayCount := 0
	for _, w := range june.Weeks {
		if len(w) != 7 {
			t.Fatalf("week has %d cells, want 7", len(w))
		}
		for i := range w {
			if w[i].Valid() {
				dayCount++
				if w[i].DayOfMonth == 3 {
					d3 = &w[i]
				}
			}
		}
	}
	if dayCount != 30 {
		t.Fatalf("June days = %d, want 30", dayCount)
	}
	if d3 == nil || d3.Reviews != 2 || d3.New != 1 || d3.Wrong != 1 {
		t.Fatalf("June 3 = %+v, want 2 reviews 1 new 1 wrong", d3)
	}

	// 五月 20 日 1 条新学。
	may := ms[1]
	found := false
	for _, w := range may.Weeks {
		for i := range w {
			if w[i].Valid() && w[i].DayOfMonth == 20 {
				found = true
				if w[i].Reviews != 1 || w[i].New != 1 {
					t.Fatalf("May 20 = %+v", w[i])
				}
			}
		}
	}
	if !found {
		t.Fatal("May 20 cell missing")
	}
}

// 每周 7 格，且第一个有效格的星期与该月 1 号一致；补白数 = (weekday+6)%7。
func TestCalendarLeadBlanks(t *testing.T) {
	now := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	ms := Calendar(nil, now, 1)
	june := ms[0]
	first := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	wantLead := (int(first.Weekday()) + 6) % 7

	lead := 0
	for _, c := range june.Weeks[0] {
		if c.Valid() {
			break
		}
		lead++
	}
	if lead != wantLead {
		t.Fatalf("lead blanks = %d, want %d", lead, wantLead)
	}
}

func TestLevel(t *testing.T) {
	cases := map[int]int{0: 0, 1: 1, 2: 1, 3: 2, 5: 2, 6: 3, 9: 3, 10: 4, 50: 4}
	for in, want := range cases {
		if got := Level(in); got != want {
			t.Errorf("Level(%d) = %d, want %d", in, got, want)
		}
	}
}
