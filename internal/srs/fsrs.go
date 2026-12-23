// Package srs 实现 FSRS-5 间隔重复调度。
//
// FSRS 用两个量描述记忆：稳定度 S（忘得多慢，单位天）与难度 D（1~10）。
// 遗忘曲线为 R(t,S) = (1 + FACTOR·t/S)^DECAY，其中 DECAY=-0.5、FACTOR=19/81。
// 在期望保留率 R=0.9 时反解出的间隔恰好约等于稳定度（天），这正是"间隔=S"
// 的由来。四档评分分别对应权重下标 0~3（首次）与后续的难度/稳定度更新。
//
// 权重取 FSRS-5 官方默认 19 参数。公式与钳制照公开描述实现；数值是否与
// 参考实现逐位一致不是目标，目标是满足记忆调度的不变量（见 fsrs_test.go）。
package srs

import (
	"math"
	"time"

	"example.com/easywords/internal/domain"
)

// FSRS-5 常量。
const (
	// decay 是遗忘曲线的幂次。
	decay = -0.5
	// factor 是遗忘曲线的缩放系数 19/81。
	factor = 19.0 / 81.0
	// minStability 是稳定度下限，防止 S^-w9 之类的项发散。
	minStability = 0.1
	// relearnDelay 是答错后快速重现的延迟。FSRS 本身不规定学习步长，
	// 这是产品层选择：错卡 10 分钟后再来一次。
	relearnDelay = 10 * time.Minute
)

// DefaultWeights 是 FSRS-5 的 19 个默认权重。
var DefaultWeights = [19]float64{
	0.40255, 1.18385, 3.173, 15.69105,
	7.1949, 0.5345, 1.4604, 0.0046,
	1.54575, 0.1192, 1.01925, 1.9395,
	0.11, 0.29605, 2.2698, 0.2315,
	2.9898, 0.51655, 0.6621,
}

// Params 是一套可替换的调度参数，便于未来按用户行为重训权重。
type Params struct {
	Weights [19]float64
	// DesiredRetention 是目标保留率，决定间隔长短（越高间隔越短）。
	DesiredRetention float64
}

// Default 返回使用官方权重、目标保留率 0.9 的参数。
func Default() Params {
	return Params{Weights: DefaultWeights, DesiredRetention: 0.9}
}

func clamp(x, lo, hi float64) float64 {
	if x < lo {
		return lo
	}
	if x > hi {
		return hi
	}
	return x
}

// initialDifficulty 计算某档评分的初始难度 D0(G)=w4-exp(w5·(G-1))+1。
func (p Params) initialDifficulty(rating domain.Rating) float64 {
	d := p.Weights[4] - math.Exp(p.Weights[5]*(float64(rating)-1)) + 1
	return clamp(d, 1, 10)
}

// nextDifficulty 按 FSRS-5 更新难度：线性阻尼后再向 D0(Easy) 均值回退。
func (p Params) nextDifficulty(prev float64, rating domain.Rating) float64 {
	delta := -p.Weights[6] * (float64(rating) - 3)
	damped := prev + delta*(10-prev)/9
	easy := p.initialDifficulty(domain.Easy)
	reverted := p.Weights[7]*easy + (1-p.Weights[7])*damped
	return clamp(reverted, 1, 10)
}

// Retrievability 计算在 now 时刻对这张卡的可提取概率 R∈(0,1]。
// 未复习过的卡没有意义，返回 0。
func (p Params) Retrievability(s domain.ReviewState, now time.Time) float64 {
	if s.UpdatedAt.IsZero() || s.Stability <= 0 {
		return 0
	}
	elapsed := now.Sub(s.UpdatedAt).Hours() / 24
	if elapsed < 0 {
		elapsed = 0
	}
	return math.Pow(1+factor*elapsed/s.Stability, decay)
}

// nextIntervalDays 由稳定度反解出间隔天数：I=(S/FACTOR)·(R^(1/DECAY)-1)。
// 复习卡至少排到 1 天后，避免"明天又到期"的抖动。
func (p Params) nextIntervalDays(stability float64) float64 {
	r := p.DesiredRetention
	if r <= 0 || r >= 1 {
		r = 0.9
	}
	days := (stability / factor) * (math.Pow(r, 1/decay) - 1)
	if days < 1 {
		days = 1
	}
	return days
}

func days(d float64) time.Duration {
	return time.Duration(d * 24 * float64(time.Hour))
}

// recallStability 是"想起来了"的稳定度增长（Hard/Good/Easy 三档）。
func (p Params) recallStability(prev domain.ReviewState, r float64, rating domain.Rating) float64 {
	hardPenalty, easyBonus := 1.0, 1.0
	if rating == domain.Hard {
		hardPenalty = p.Weights[15]
	}
	if rating == domain.Easy {
		easyBonus = p.Weights[16]
	}
	s := prev.Stability * (1 +
		math.Exp(p.Weights[8])*(11-prev.Difficulty)*
			math.Pow(prev.Stability, -p.Weights[9])*
			(math.Exp(p.Weights[10]*(1-r))-1)*
			hardPenalty*easyBonus)
	return s
}

// forgetStability 是答错（Again）后的稳定度重估，通常显著下降。
func (p Params) forgetStability(prev domain.ReviewState, r float64) float64 {
	return p.Weights[11] *
		math.Pow(prev.Difficulty, -p.Weights[12]) *
		(math.Pow(prev.Stability+1, p.Weights[13]) - 1) *
		math.Exp(p.Weights[14]*(1-r))
}

// Init 为一张新卡建立初始状态。Again 进入学习阶段并 10 分钟后重现；
// 其余档位直接进入复习阶段。
func (p Params) Init(cardID string, rating domain.Rating, now time.Time) domain.ReviewState {
	if !rating.Valid() {
		rating = domain.Good
	}
	s := p.Weights[int(rating)-1]
	if s < minStability {
		s = minStability
	}
	st := domain.ReviewState{
		CardID:     cardID,
		Stability:  s,
		Difficulty: p.initialDifficulty(rating),
		Reps:       1,
		LastRating: rating,
		UpdatedAt:  now,
	}
	if rating == domain.Again {
		st.State = domain.StateLearning
		st.DueAt = now.Add(relearnDelay)
	} else {
		st.State = domain.StateReview
		st.DueAt = now.Add(days(p.nextIntervalDays(s)))
	}
	return st
}

// Next 推进一次复习：给定旧状态与本次评分，返回新状态。
// 对新卡等价于 Init。
func (p Params) Next(prev domain.ReviewState, rating domain.Rating, now time.Time) domain.ReviewState {
	if !rating.Valid() {
		rating = domain.Good
	}
	if prev.IsNew() || prev.Stability <= 0 {
		return p.Init(prev.CardID, rating, now)
	}

	elapsedDays := now.Sub(prev.UpdatedAt).Hours() / 24
	if elapsedDays < 0 {
		elapsedDays = 0
	}
	r := p.Retrievability(prev, now)

	next := prev
	next.Reps = prev.Reps + 1
	next.LastRating = rating
	next.UpdatedAt = now
	next.Difficulty = p.nextDifficulty(prev.Difficulty, rating)

	var s float64
	switch {
	case rating == domain.Again:
		s = p.forgetStability(prev, r)
		next.Lapses = prev.Lapses + 1
		next.State = domain.StateRelearning
		next.DueAt = now.Add(relearnDelay)
	case elapsedDays < 1:
		// 当天内的短时复习用 FSRS-5 的短时稳定度公式，避免把
		// 同一天的反复练习误当成一次跨日遗忘。
		s = prev.Stability * math.Exp(p.Weights[17]*(float64(rating)-3+p.Weights[18]))
		next.State = domain.StateReview
		next.DueAt = now.Add(days(p.nextIntervalDays(s)))
	default:
		s = p.recallStability(prev, r, rating)
		next.State = domain.StateReview
		next.DueAt = now.Add(days(p.nextIntervalDays(s)))
	}

	if s < minStability {
		s = minStability
	}
	next.Stability = s
	return next
}
