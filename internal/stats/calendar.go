package stats

import (
	"time"

	"example.com/easywords/internal/domain"
)

// Day 是日历里的一格。DayOfMonth 为 0 表示补白格（月初/月末对齐用）。
type Day struct {
	Day        time.Time
	DayOfMonth int
	Reviews    int
	New        int
	Wrong      int
}

// Valid 报告这格是否是一个真实的日子（而非补白）。
func (d Day) Valid() bool { return d.DayOfMonth > 0 }

// Month 是一个月的网格：Weeks 里每周 7 格，周一起始。
type Month struct {
	Year  int
	Mon   time.Month
	Weeks [][]Day
}

// daySum 是某天的复习汇总。
type daySum struct {
	reviews, new, wrong int
}

// Calendar 返回最近 months 个月（含当前月）的日历网格，最新月在最前。
// 每格统计当天的复习数与新学数，按 now 所在时区的自然日切分。
func Calendar(logs []domain.ReviewLog, now time.Time, months int) []Month {
	if months <= 0 {
		return nil
	}
	perDay := make(map[time.Time]daySum, len(logs))
	for _, l := range logs {
		d := dayStart(l.RatedAt.In(now.Location()))
		s := perDay[d]
		s.reviews++
		if l.NewCard {
			s.new++
		}
		if l.Rating == domain.Again {
			s.wrong++
		}
		perDay[d] = s
	}

	loc := now.Location()
	curYear, curMon, _ := now.Date()
	out := make([]Month, 0, months)
	for i := 0; i < months; i++ {
		first := time.Date(curYear, curMon, 1, 0, 0, 0, 0, loc).AddDate(0, -i, 0)
		out = append(out, buildMonth(first, perDay))
	}
	return out
}

// buildMonth 构造某个月的周网格（周一起始）。
func buildMonth(first time.Time, perDay map[time.Time]daySum) Month {
	y, m, _ := first.Date()
	// 周一起始：把 Weekday 换算成 0=周一 … 6=周日。
	lead := (int(first.Weekday()) + 6) % 7
	daysInMonth := first.AddDate(0, 1, -1).Day()

	cells := make([]Day, 0, lead+daysInMonth+6)
	for i := 0; i < lead; i++ {
		cells = append(cells, Day{})
	}
	for day := 1; day <= daysInMonth; day++ {
		d := time.Date(y, m, day, 0, 0, 0, 0, first.Location())
		s := perDay[d]
		cells = append(cells, Day{Day: d, DayOfMonth: day, Reviews: s.reviews, New: s.new, Wrong: s.wrong})
	}
	// 补齐到整周。
	for len(cells)%7 != 0 {
		cells = append(cells, Day{})
	}

	weeks := make([][]Day, 0, len(cells)/7)
	for i := 0; i < len(cells); i += 7 {
		weeks = append(weeks, cells[i:i+7])
	}
	return Month{Year: y, Mon: m, Weeks: weeks}
}

// Level 把复习次数映射到 0~4 的热力等级，供 UI 上色。
func Level(reviews int) int {
	switch {
	case reviews <= 0:
		return 0
	case reviews <= 2:
		return 1
	case reviews <= 5:
		return 2
	case reviews <= 9:
		return 3
	default:
		return 4
	}
}
