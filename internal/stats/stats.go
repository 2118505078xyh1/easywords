// Package stats 从复习日志计算用户可见的进度指标。
//
// 输入是只追加的 ReviewLog 列表，输出是今日复习数、今日新学数与连续
// 学习天数。全部是纯函数，时间以传入的 now 为准（便于测试），按 now
// 所在时区的自然日切分。
package stats

import (
	"time"

	"example.com/easywords/internal/domain"
)

// dayStart 返回 t 在自身时区当天的零点。
func dayStart(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// Today 返回 now 当天（本地自然日）的复习次数、新学数量与错误次数。
// 复习不含新学：新学 = 评分前还是新卡的记录，复习 = 其余记录，两者互不
// 重叠，相加等于当天答题总数。评分为 Again 记为错误。
func Today(logs []domain.ReviewLog, now time.Time) (reviewed, newLearned, wrong int) {
	start := dayStart(now)
	end := start.AddDate(0, 0, 1)
	for _, l := range logs {
		local := l.RatedAt.In(now.Location())
		if local.Before(start) || !local.Before(end) {
			continue
		}
		if l.NewCard {
			newLearned++
		} else {
			reviewed++
		}
		if l.Rating == domain.Again {
			wrong++
		}
	}
	return reviewed, newLearned, wrong
}

// Streak 返回以"今天或昨天"结尾的连续学习天数。
//
// 今天还没学不算断签——只要昨天学过就仍然连续，给用户当天补上的机会；
// 一旦某天完全空档，连续计数即终止。
func Streak(logs []domain.ReviewLog, now time.Time) int {
	if len(logs) == 0 {
		return 0
	}
	days := make(map[time.Time]bool, len(logs))
	for _, l := range logs {
		days[dayStart(l.RatedAt.In(now.Location()))] = true
	}
	day := dayStart(now)
	if !days[day] {
		day = day.AddDate(0, 0, -1)
	}
	streak := 0
	for days[day] {
		streak++
		day = day.AddDate(0, 0, -1)
	}
	return streak
}

// LastRatingByCard 返回每张卡最近一次评分。日志按追加顺序遍历，后者覆盖前者。
func LastRatingByCard(logs []domain.ReviewLog) map[string]domain.Rating {
	out := make(map[string]domain.Rating, len(logs))
	for _, l := range logs {
		out[l.CardID] = l.Rating
	}
	return out
}

// WrongSet 返回"错题本"里的卡片：最近一次评分是 Again 的卡。
// 一旦某张卡后来答对，它就不再属于错题本——这样错题本自动收敛，
// 不会无限膨胀。
func WrongSet(logs []domain.ReviewLog) map[string]bool {
	last := LastRatingByCard(logs)
	out := make(map[string]bool)
	for id, r := range last {
		if r == domain.Again {
			out[id] = true
		}
	}
	return out
}

// DayCount 是某一天的复习统计。
type DayCount struct {
	Day     time.Time
	Reviews int
	New     int
	Wrong   int
}

// DailyCounts 返回最近 n 天（含今天，从旧到新）每天的复习数与新学数。
func DailyCounts(logs []domain.ReviewLog, now time.Time, n int) []DayCount {
	if n <= 0 {
		return nil
	}
	out := make([]DayCount, n)
	today := dayStart(now)
	for i := 0; i < n; i++ {
		out[i].Day = today.AddDate(0, 0, -(n - 1 - i))
	}
	index := make(map[time.Time]int, n)
	for i := range out {
		index[out[i].Day] = i
	}
	for _, l := range logs {
		ds := dayStart(l.RatedAt.In(now.Location()))
		if i, ok := index[ds]; ok {
			out[i].Reviews++
			if l.NewCard {
				out[i].New++
			}
			if l.Rating == domain.Again {
				out[i].Wrong++
			}
		}
	}
	return out
}

// Accuracy 返回正确率百分比，四舍五入到整数；没有作答时返回 0。
func Accuracy(correct, total int) int {
	if total <= 0 || correct <= 0 {
		return 0
	}
	if correct > total {
		correct = total
	}
	return (correct*200 + total) / (2 * total)
}
