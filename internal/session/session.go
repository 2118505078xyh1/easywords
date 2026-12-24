// Package session 决定"现在该学哪张卡"。
//
// 它把今日队列拆成两段：先到期的复习卡（按到期时间从早到晚），再是每天
// 额度内的新卡。这样用户先巩固旧记忆，再学新东西，符合间隔重复的常规做法。
package session

import (
	"sort"
	"time"

	"example.com/easywords/internal/domain"
)

// Limits 是每日上限与今日已完成的数量。上限为 0 表示不限制；
// Done 字段让“每日上限”按天扣减（今日已学/已复习的不再重复给）。
type Limits struct {
	NewPerDay    int
	ReviewPerDay int
	NewDone      int
	ReviewDone   int
}

func capLimit(n int) int {
	if n < 0 {
		return 0
	}
	return n
}

// BuildQueue 生成当前应该学习的卡片顺序。
//
//   - 到期复习卡：有状态、非新卡、DueAt<=now，按 DueAt 升序（越拖越靠前）。
//   - 新卡：没有状态或状态为 new，按下标顺序（保持导入顺序）。
//
// 结果是有序的，调用方每次取队首即可；重复调用是幂等的。
func BuildQueue(cards []domain.Card, states map[string]domain.ReviewState, now time.Time, limits Limits) []domain.Card {
	var due, fresh []domain.Card

	for _, card := range cards {
		st, ok := states[card.ID]
		if !ok || st.IsNew() {
			fresh = append(fresh, card)
			continue
		}
		if !st.DueAt.After(now) {
			due = append(due, card)
		}
	}

	// 按到期时间排序。用 SliceStable 让同一时刻的卡保持原始导入顺序，
	// 避免每次渲染队列抖动导致"同一张卡反复出现在队首"。
	sort.SliceStable(due, func(i, j int) bool {
		return states[due[i].ID].DueAt.Before(states[due[j].ID].DueAt)
	})

	if lim := capLimit(limits.ReviewPerDay); lim > 0 {
		rem := lim - limits.ReviewDone
		if rem < 0 {
			rem = 0
		}
		if len(due) > rem {
			due = due[:rem]
		}
	}
	if lim := capLimit(limits.NewPerDay); lim > 0 {
		rem := lim - limits.NewDone
		if rem < 0 {
			rem = 0
		}
		if len(fresh) > rem {
			fresh = fresh[:rem]
		}
	}

	out := make([]domain.Card, 0, len(due)+len(fresh))
	out = append(out, due...)
	out = append(out, fresh...)
	return out
}

// FreshCount 统计尚未学过的新卡数量（从未出现在 states 或状态为 new）。
func FreshCount(cards []domain.Card, states map[string]domain.ReviewState) int {
	n := 0
	for _, card := range cards {
		st, ok := states[card.ID]
		if !ok || st.IsNew() {
			n++
		}
	}
	return n
}

// DueCount 统计此刻到期的复习卡数量，用于状态行展示。
func DueCount(cards []domain.Card, states map[string]domain.ReviewState, now time.Time) int {
	n := 0
	for _, card := range cards {
		st, ok := states[card.ID]
		if !ok || st.IsNew() {
			continue
		}
		if !st.DueAt.After(now) {
			n++
		}
	}
	return n
}

// FilterByDeck 返回属于 deckID 的卡片。deckID 为空时返回全部，
// 方便“全部卡组”视图。保持输入顺序，不复制底层数组。
func FilterByDeck(cards []domain.Card, deckID string) []domain.Card {
	if deckID == "" {
		return cards
	}
	out := make([]domain.Card, 0, len(cards))
	for _, card := range cards {
		if card.DeckID == deckID {
			out = append(out, card)
		}
	}
	return out
}
