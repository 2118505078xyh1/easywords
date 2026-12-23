package srs

import (
	"testing"
	"time"

	"example.com/easywords/internal/domain"
)

func TestDefaultWeightsHas19Params(t *testing.T) {
	if len(DefaultWeights) != 19 {
		t.Fatalf("FSRS-5 needs 19 weights, got %d", len(DefaultWeights))
	}
}

// 首次复习：越容易的评分给出的初始稳定度越高。
func TestInitStabilityGrowsWithRating(t *testing.T) {
	p := Default()
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	prev := 0.0
	for _, r := range []domain.Rating{domain.Again, domain.Hard, domain.Good, domain.Easy} {
		st := p.Init("c1", r, now)
		if st.Stability < prev {
			t.Fatalf("rating %d stability %v < previous %v", r, st.Stability, prev)
		}
		prev = st.Stability
	}
}

// Again 进入学习阶段且 10 分钟后重现；其余档位进入复习阶段。
func TestInitAgainRelearnsSoon(t *testing.T) {
	p := Default()
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	again := p.Init("c1", domain.Again, now)
	if again.State != domain.StateLearning {
		t.Errorf("Again state = %q, want learning", again.State)
	}
	if got := again.DueAt.Sub(now); got != relearnDelay {
		t.Errorf("Again due in %v, want %v", got, relearnDelay)
	}
	good := p.Init("c2", domain.Good, now)
	if good.State != domain.StateReview {
		t.Errorf("Good state = %q, want review", good.State)
	}
	if !good.DueAt.After(now.Add(24 * time.Hour)) {
		t.Errorf("Good due %v should be at least a day out", good.DueAt)
	}
}

func TestDifficultyStaysWithinBounds(t *testing.T) {
	p := Default()
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	for _, r := range []domain.Rating{domain.Again, domain.Hard, domain.Good, domain.Easy} {
		st := p.Init("c", r, now)
		if st.Difficulty < 1 || st.Difficulty > 10 {
			t.Errorf("rating %d difficulty %v out of [1,10]", r, st.Difficulty)
		}
	}
}

// 复习到期后：稳定度必须满足 Easy > Good > Hard。
// 这条是调度正确性的核心不变量——若权重接线接反了，这里会立刻红。
func TestRecallStabilityOrdering(t *testing.T) {
	p := Default()
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	base := domain.ReviewState{
		CardID: "c1", Stability: 5, Difficulty: 5,
		State: domain.StateReview, UpdatedAt: now, Reps: 3,
	}
	later := now.Add(5 * 24 * time.Hour)

	hard := p.Next(base, domain.Hard, later)
	good := p.Next(base, domain.Good, later)
	easy := p.Next(base, domain.Easy, later)

	if !(hard.Stability < good.Stability && good.Stability < easy.Stability) {
		t.Fatalf("stability order wrong: hard=%v good=%v easy=%v",
			hard.Stability, good.Stability, easy.Stability)
	}
}

// 答错必须：进入重学、lapse+1、难度不低于答对、间隔缩短到 10 分钟。
func TestAgainIsALapse(t *testing.T) {
	p := Default()
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	base := domain.ReviewState{
		CardID: "c1", Stability: 20, Difficulty: 4,
		State: domain.StateReview, UpdatedAt: now, Reps: 5,
	}
	later := now.Add(20 * 24 * time.Hour)

	again := p.Next(base, domain.Again, later)
	easy := p.Next(base, domain.Easy, later)

	if again.State != domain.StateRelearning {
		t.Errorf("state = %q, want relearning", again.State)
	}
	if again.Lapses != base.Lapses+1 {
		t.Errorf("lapses = %d, want %d", again.Lapses, base.Lapses+1)
	}
	if again.Difficulty <= easy.Difficulty {
		t.Errorf("again difficulty %v should exceed easy %v", again.Difficulty, easy.Difficulty)
	}
	if got := again.DueAt.Sub(later); got != relearnDelay {
		t.Errorf("again due in %v, want %v", got, relearnDelay)
	}
	if again.Stability >= base.Stability {
		t.Errorf("a lapse should lower stability, got %v from %v", again.Stability, base.Stability)
	}
}

// 可提取性必须随时间单调下降，并在复习当刻约等于 1。
func TestRetrievabilityDecays(t *testing.T) {
	p := Default()
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	st := domain.ReviewState{
		CardID: "c1", Stability: 10, Difficulty: 5,
		State: domain.StateReview, UpdatedAt: now,
	}
	if r := p.Retrievability(st, now); r < 0.99 {
		t.Fatalf("retrievability at review moment = %v, want ~1", r)
	}
	prev := 1.1
	for d := 0; d <= 60; d += 5 {
		r := p.Retrievability(st, now.Add(time.Duration(d)*24*time.Hour))
		if r > prev {
			t.Fatalf("retrievability rose at day %d: %v > %v", d, r, prev)
		}
		prev = r
	}
	// R(60天, S=10) = (1 + (19/81)*6)^-0.5 ≈ 0.644，明确小于 1 且大于 0。
	if prev <= 0 || prev >= 0.8 {
		t.Fatalf("after 60 days with S=10, R=%v should be clearly below 1", prev)
	}
}

// 间隔随稳定度单调增，且目标保留率越高间隔越短。
func TestIntervalMonotonic(t *testing.T) {
	p := Default()
	if p.nextIntervalDays(10) <= p.nextIntervalDays(5) {
		t.Fatal("interval must grow with stability")
	}
	strict := p
	strict.DesiredRetention = 0.95
	if strict.nextIntervalDays(10) >= p.nextIntervalDays(10) {
		t.Fatal("higher desired retention must give a shorter interval")
	}
}

// 非法评分不能污染权重下标：应被当作 Good 处理而不是 panic。
func TestInvalidRatingFallsBack(t *testing.T) {
	p := Default()
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	st := p.Init("c1", domain.Rating(99), now)
	if st.LastRating != domain.Good {
		t.Fatalf("invalid rating kept as %d, want Good", st.LastRating)
	}
}

// 新卡走 Next 等价于 Init，不会因为 Reps=0 之类的边界出错。
func TestNextOnNewCardIsInit(t *testing.T) {
	p := Default()
	now := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	st := p.Next(domain.ReviewState{CardID: "c1"}, domain.Good, now)
	if st.Reps != 1 || st.Stability <= 0 {
		t.Fatalf("Next on new card gave %+v", st)
	}
}
