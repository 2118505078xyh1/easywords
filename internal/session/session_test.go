package session

import (
	"testing"
	"time"

	"example.com/easywords/internal/domain"
)

func card(id string) domain.Card { return domain.Card{ID: id, Mode: domain.ModeWord} }

func dueState(id string, due time.Time) domain.ReviewState {
	return domain.ReviewState{CardID: id, Stability: 5, Difficulty: 5, State: domain.StateReview, DueAt: due}
}

// 到期复习卡必须排在新卡前面。
func TestDueBeforeNew(t *testing.T) {
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	cards := []domain.Card{card("a"), card("b"), card("c")}
	states := map[string]domain.ReviewState{
		"a": dueState("a", now.Add(-time.Hour)),
		// b 是新卡（无状态）
		"c": dueState("c", now.Add(72*time.Hour)), // 未到期
	}
	q := BuildQueue(cards, states, now, Limits{})
	if len(q) != 2 {
		t.Fatalf("queue len = %d, want 2 (due a + new b)", len(q))
	}
	if q[0].ID != "a" || q[1].ID != "b" {
		t.Fatalf("queue order = %v, want [a b]", ids(q))
	}
}

// 多张到期卡按到期时间从早到晚。
func TestDueSortedByOverdue(t *testing.T) {
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	cards := []domain.Card{card("a"), card("b"), card("c")}
	states := map[string]domain.ReviewState{
		"a": dueState("a", now.Add(-1*time.Hour)),
		"b": dueState("b", now.Add(-48*time.Hour)),
		"c": dueState("c", now.Add(-24*time.Hour)),
	}
	q := BuildQueue(cards, states, now, Limits{})
	if got := ids(q); len(got) != 3 || got[0] != "b" || got[1] != "c" || got[2] != "a" {
		t.Fatalf("order = %v, want [b c a]", got)
	}
}

// 每日新卡上限生效，且不影响复习卡。
func TestNewPerDayLimit(t *testing.T) {
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	cards := []domain.Card{card("a"), card("b"), card("c"), card("d")}
	states := map[string]domain.ReviewState{
		"a": dueState("a", now.Add(-time.Hour)),
	}
	q := BuildQueue(cards, states, now, Limits{NewPerDay: 2})
	if len(q) != 3 { // 1 due + 2 new
		t.Fatalf("len = %d, want 3", len(q))
	}
	if q[0].ID != "a" {
		t.Fatalf("due card not first: %v", ids(q))
	}
}

// 复习上限生效。
func TestReviewPerDayLimit(t *testing.T) {
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	cards := []domain.Card{card("a"), card("b"), card("c")}
	states := map[string]domain.ReviewState{
		"a": dueState("a", now.Add(-3*time.Hour)),
		"b": dueState("b", now.Add(-2*time.Hour)),
		"c": dueState("c", now.Add(-1*time.Hour)),
	}
	q := BuildQueue(cards, states, now, Limits{ReviewPerDay: 2})
	if len(q) != 2 || q[0].ID != "a" || q[1].ID != "b" {
		t.Fatalf("queue = %v, want the two oldest due", ids(q))
	}
}

// 全部到期且无限制时，队列必须与输入稳定（不抖动）。
func TestQueueIsStable(t *testing.T) {
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	cards := []domain.Card{card("a"), card("b"), card("c")}
	states := map[string]domain.ReviewState{}
	q1 := BuildQueue(cards, states, now, Limits{})
	q2 := BuildQueue(cards, states, now, Limits{})
	if ids(q1)[0] != ids(q2)[0] {
		t.Fatalf("queue jittered: %v vs %v", ids(q1), ids(q2))
	}
}

func TestDueCount(t *testing.T) {
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	cards := []domain.Card{card("a"), card("b"), card("c")}
	states := map[string]domain.ReviewState{
		"a": dueState("a", now.Add(-time.Hour)),
		"c": dueState("c", now.Add(time.Hour)),
	}
	if got := DueCount(cards, states, now); got != 1 {
		t.Fatalf("due count = %d, want 1", got)
	}
}

func ids(cards []domain.Card) []string {
	out := make([]string, len(cards))
	for i, c := range cards {
		out[i] = c.ID
	}
	return out
}

// 今日已完成的量会从每日上限里扣掉，每日上限按天生效。
func TestDoneCountsSubtractFromLimits(t *testing.T) {
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	cards := []domain.Card{card("a"), card("b"), card("c"), card("d")}
	states := map[string]domain.ReviewState{
		"a": dueState("a", now.Add(-time.Hour)),
		"b": dueState("b", now.Add(-2*time.Hour)),
	}
	// 今日已学新词 1 张、已复习 1 张 → 各只剩 1 个名额：b（最早到期）+ c（第一张新卡）。
	q := BuildQueue(cards, states, now, Limits{NewPerDay: 2, ReviewPerDay: 2, NewDone: 1, ReviewDone: 1})
	if got := ids(q); len(got) != 2 || got[0] != "b" || got[1] != "c" {
		t.Fatalf("queue = %v, want [b c]", got)
	}
	// 已超额时不再安排。
	q = BuildQueue(cards, states, now, Limits{NewPerDay: 1, ReviewPerDay: 1, NewDone: 5, ReviewDone: 5})
	if len(q) != 0 {
		t.Fatalf("queue = %v, want empty", ids(q))
	}
}

func TestFreshCount(t *testing.T) {
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	cards := []domain.Card{card("a"), card("b"), card("c")}
	states := map[string]domain.ReviewState{
		"a": dueState("a", now.Add(-time.Hour)),
		"c": {CardID: "c", State: domain.StateNew},
	}
	if got := FreshCount(cards, states); got != 2 {
		t.Fatalf("fresh = %d, want 2 (b missing + c new)", got)
	}
}
