// Package domain 定义记忆卡片应用的核心类型。
//
// 这一层刻意不依赖任何 UI 或框架：它只描述"一张卡片是什么、一次复习把它的
// 状态改成了什么"。因此 internal/ 下的所有包都能用纯 `go test` 验证，
// 不需要启动 NSGo 的渲染后端。
package domain

import "time"

// Mode 是卡组的类型。两种模式共用同一个调度内核，只是卡片正反面含义不同。
type Mode string

const (
	// ModeWord 是背单词：正面单词，背面释义/音标/例句。
	ModeWord Mode = "word"
	// ModeQuiz 是刷题：正面题干+选项，背面答案+解析。
	ModeQuiz Mode = "quiz"
)

// Valid 报告模式是否是已知取值。
func (m Mode) Valid() bool { return m == ModeWord || m == ModeQuiz }

// Rating 是用户对一张卡的自评，对应 FSRS 的四档。
// 数值与 FSRS 权重下标一一对应（Again=1 … Easy=4），不要随意改动。
type Rating int

const (
	// Again 表示"完全忘了"，会记为一次 lapse 并很快重来。
	Again Rating = 1
	// Hard 表示"想起来了但很吃力"。
	Hard Rating = 2
	// Good 表示"正常想起来"。
	Good Rating = 3
	// Easy 表示"太简单了"，间隔拉得更长。
	Easy Rating = 4
)

// Valid 报告评分是否落在合法区间。越界评分会污染 FSRS 权重下标，
// 所以调度器入口必须先用它把关。
func (r Rating) Valid() bool { return r >= Again && r <= Easy }

// CardState 是 FSRS 意义上的卡片阶段。
type CardState string

const (
	// StateNew 表示从未复习过。
	StateNew CardState = "new"
	// StateLearning 表示刚学过、还在当天强化。
	StateLearning CardState = "learning"
	// StateReview 表示进入长期复习。
	StateReview CardState = "review"
	// StateRelearning 表示复习答错后重新学习。
	StateRelearning CardState = "relearning"
)

// Card 是一张学习卡片。
type Card struct {
	ID     string `json:"id"`
	DeckID string `json:"deck_id"`
	Mode   Mode   `json:"mode"`
	Front  string `json:"front"`
	Back   string `json:"back"`
	// Extra 承载模式相关的附加字段：音标、例句、options、answerIndex 等。
	// 用 map 而不是穷举字段，是为了让两种模式共用同一个存储结构。
	Extra map[string]any `json:"extra,omitempty"`
	Tags  []string       `json:"tags,omitempty"`
}

// ReviewState 是某张卡的调度状态，由 srs 包推进。
type ReviewState struct {
	CardID string `json:"card_id"`
	// Stability 是记忆稳定度（天）。越大表示忘得越慢。
	Stability float64 `json:"stability"`
	// Difficulty 是难度，钳制在 [1,10]。
	Difficulty float64   `json:"difficulty"`
	DueAt      time.Time `json:"due_at"`
	Reps       int       `json:"reps"`
	Lapses     int       `json:"lapses"`
	State      CardState `json:"state"`
	LastRating Rating    `json:"last_rating"`
	// UpdatedAt 是上一次复习发生的时刻，用来计算经过天数与可提取性。
	UpdatedAt time.Time `json:"updated_at"`
}

// IsNew 报告这张卡是否还没被调度过。零值（State 为空）也视为新卡，
// 这样"从未出现在 states 表里"和"显式写成 new"行为一致。
func (s ReviewState) IsNew() bool { return s.State == "" || s.State == StateNew }

// Deck 是一个卡组：一组同模式、可整体学习/切换的卡片。
// 多卡组让用户可以分开背不同词表（如"四级"和"GRE"）。
type Deck struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Mode Mode   `json:"mode"`
}

// ReviewLog 是一次复习的只追加记录，用来算今日进度、连续天数与保持率。
// 它不参与调度，删掉也不影响卡片状态，因此可以安全地定期清理。
type ReviewLog struct {
	CardID  string    `json:"card_id"`
	DeckID  string    `json:"deck_id"`
	RatedAt time.Time `json:"rated_at"`
	Rating  Rating    `json:"rating"`
	// NewCard 表示这次评分前卡片还是新卡——用来区分"新学"与"复习"。
	NewCard bool `json:"new_card"`
}

// RoundStat 是某本词书某一轮背诵的答题统计，用于计算该轮正确率。
type RoundStat struct {
	Total   int `json:"total"`
	Correct int `json:"correct"`
}

// Settings 是用户可调的每日上限。
type Settings struct {
	DailyNew    int `json:"daily_new"`
	DailyReview int `json:"daily_review"`
}

// DefaultSettings 返回默认上限。
func DefaultSettings() Settings { return Settings{DailyNew: 200, DailyReview: 200} }

// Normalized 把负数钳到 0，避免非法配置让队列永远为空。
func (s Settings) Normalized() Settings {
	if s.DailyNew < 0 {
		s.DailyNew = 0
	}
	if s.DailyReview < 0 {
		s.DailyReview = 0
	}
	return s
}
