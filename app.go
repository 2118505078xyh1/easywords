// Command easywords 是一个完全本地运行的背单词应用。
//
// 界面走「原生简洁」风：浅色底、白色卡片、克制的留白与语义色。
// 背单词与刷题都以"题干 + 选项 → 判分反馈"的统一形式呈现；单词的四个
// 选项由其它单词的释义自动生成（见 internal/quiz.WordOptions）。
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/nsgo-dev/nsgo/updater"

	"example.com/easywords/internal/dictionary"
	"example.com/easywords/internal/domain"
	"example.com/easywords/internal/quiz"
	"example.com/easywords/internal/session"
	"example.com/easywords/internal/srs"
	"example.com/easywords/internal/stats"
)

// storageKey 是存档在设备存储里的键名。改 app id 只换了数据目录，
// 键名保持不变，所以旧存档搬过来后直接就能读。
const storageKey = "cardgo"

// dataVersion: v2 引入卡组/日志/设置。结构再变时 +1 并补 migrateData。
const dataVersion = 11

// maxStoredLogs 限制存档保留的复习日志条数。日志只用于统计，
// 留最近这么多条足够覆盖日历与连续天数，也避免存档无限增长。
const maxStoredLogs = 12000

// AppData 是应用的全部持久化状态。
type AppData struct {
	Decks    []domain.Deck                 `json:"decks"`
	Cards    []domain.Card                 `json:"cards"`
	States   map[string]domain.ReviewState `json:"states"`
	Logs     []domain.ReviewLog            `json:"logs"`
	Settings domain.Settings               `json:"settings"`
	// AutoSpeak 控制换题时是否自动朗读单词，默认开。
	AutoSpeak bool `json:"auto_speak"`
	// ReciteCounts 记录每本词书"已背次数"，键是卡组 ID。
	ReciteCounts map[string]int `json:"recite_counts,omitempty"`
	// RoundStats 记录每本词书每一轮的答题总数与正确数，键是卡组 ID，
	// 下标 0 对应第 1 轮。
	RoundStats map[string][]domain.RoundStat `json:"round_stats,omitempty"`
	ActiveDeck string                        `json:"active_deck"`
	// Theme 是界面外观："light"、"dark" 或空/"system"（跟随系统）。
	Theme string `json:"theme,omitempty"`
}

// appDataStored 是存档里实际写入的字段。内置词书的卡片不写进来：
// 卡片内容由二进制里的词书确定性地重建，存档只保存学习进度，
// 否则两万多张卡会把存档撑过存储配额（5MB）。
type appDataStored struct {
	Decks        []domain.Deck                 `json:"decks"`
	Cards        []domain.Card                 `json:"cards,omitempty"`
	States       map[string]domain.ReviewState `json:"states"`
	Logs         []domain.ReviewLog            `json:"logs"`
	Settings     domain.Settings               `json:"settings"`
	AutoSpeak    bool                          `json:"auto_speak"`
	ReciteCounts map[string]int                `json:"recite_counts,omitempty"`
	RoundStats   map[string][]domain.RoundStat `json:"round_stats,omitempty"`
	ActiveDeck   string                        `json:"active_deck"`
	Theme        string                        `json:"theme,omitempty"`
}

// MarshalJSON 只写出学习进度与自定义卡片，内置卡片由 builtinData 重建。
func (d AppData) MarshalJSON() ([]byte, error) {
	builtin := make(map[string]bool, len(dictionary.Books()))
	for _, b := range dictionary.Books() {
		builtin[b.ID] = true
	}
	custom := make([]domain.Card, 0)
	for _, c := range d.Cards {
		if !builtin[c.DeckID] {
			custom = append(custom, c)
		}
	}
	logs := d.Logs
	if len(logs) > maxStoredLogs {
		logs = logs[len(logs)-maxStoredLogs:]
	}
	return json.Marshal(appDataStored{
		Decks: d.Decks, Cards: custom, States: d.States, Logs: logs,
		Settings: d.Settings, AutoSpeak: d.AutoSpeak,
		ReciteCounts: d.ReciteCounts, RoundStats: d.RoundStats,
		ActiveDeck: d.ActiveDeck, Theme: d.Theme,
	})
}

// UnmarshalJSON 读入存档后立刻用内置词书重建卡组与卡片，
// 并把旧存档里按卡片 ID 记录的状态按 (卡组, 词面) 挂到新卡上。
func (d *AppData) UnmarshalJSON(raw []byte) error {
	var s appDataStored
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	*d = reconcileBuiltins(AppData{
		Decks: s.Decks, Cards: s.Cards, States: s.States, Logs: s.Logs,
		Settings: s.Settings, AutoSpeak: s.AutoSpeak,
		ReciteCounts: s.ReciteCounts, RoundStats: s.RoundStats,
		ActiveDeck: s.ActiveDeck, Theme: s.Theme,
	})
	return nil
}

// builtinData 由内置词书构建全部卡组与卡片，只构建一次：卡片是只读的。
var (
	builtinOnce  sync.Once
	builtinDecks []domain.Deck
	builtinCards []domain.Card
)

func builtinData() ([]domain.Deck, []domain.Card) {
	builtinOnce.Do(func() {
		builtinDecks = make([]domain.Deck, 0, len(dictionary.Books()))
		for _, book := range dictionary.Books() {
			builtinDecks = append(builtinDecks, domain.Deck{ID: book.ID, Name: book.Name, Mode: domain.ModeWord})
			seq := 0
			for _, e := range book.Entries {
				// 跳过太短的虚词（a/an/the 之类），它们不适合作为选择题考点。
				if len([]rune(e.Word)) < 2 || isStopword(e.Word) {
					continue
				}
				seq++
				builtinCards = append(builtinCards, domain.Card{
					ID:     fmt.Sprintf("%s-%d", book.ID, seq),
					DeckID: book.ID,
					Mode:   domain.ModeWord,
					Front:  e.Word,
					Back:   e.Meaning,
					Extra:  cardExtra(book.ID, e),
				})
			}
		}
	})
	return builtinDecks, builtinCards
}

// 界面外观的持久化取值。
const (
	themeSystem = "system"
	themeLight  = "light"
	themeDark   = "dark"
)

// normalizeTheme 把存档里的外观值归一到三个合法取值，未知值回退为跟随系统。
func normalizeTheme(name string) string {
	switch name {
	case themeLight, themeDark:
		return name
	default:
		return themeSystem
	}
}

// appearanceOf 把持久化取值映射成 NSGo 的外观设置。
func appearanceOf(name string) core.Appearance {
	switch normalizeTheme(name) {
	case themeLight:
		return core.AppearanceLight
	case themeDark:
		return core.AppearanceDark
	default:
		return core.AppearanceSystem
	}
}

func migrateData(from int, raw json.RawMessage) (json.RawMessage, error) {
	if from >= dataVersion {
		return raw, nil
	}
	var d AppData
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("升级存档失败: %w", err)
	}
	if d.States == nil {
		d.States = map[string]domain.ReviewState{}
	}
	if d.Settings == (domain.Settings{}) {
		d.Settings = domain.DefaultSettings()
	}
	// 旧版本未记录发音开关时默认开启。
	if from < 3 && !bytes.Contains(raw, []byte(`"auto_speak"`)) {
		d.AutoSpeak = true
	}
	// v7 起新词默认从 20 调到 200；旧存档里仍是旧默认值的跟着升级。
	if from < 7 && d.Settings.DailyNew == 20 {
		d.Settings.DailyNew = 200
	}
	d = reconcileBuiltins(d)
	if d.ActiveDeck == "" && len(d.Decks) > 0 {
		d.ActiveDeck = d.Decks[0].ID
	}
	return json.Marshal(d)
}

// reconcileBuiltins 把存档里的进度对齐到当前二进制里的内置词书。
//
// 内置词书会随版本变化，卡片 ID 也可能变。这里按 (卡组, 词面) 把旧状态
// 迁到新卡 ID 上；内置卡片本身不写存档，一律由 builtinData 重建。
// 自定义卡组（非内置）的卡片原样保留。
func reconcileBuiltins(d AppData) AppData {
	decksBuiltin, cardsBuiltin := builtinData()
	if d.States == nil {
		d.States = map[string]domain.ReviewState{}
	}

	builtinIDs := make(map[string]bool, len(decksBuiltin))
	for _, dk := range decksBuiltin {
		builtinIDs[dk.ID] = true
	}

	// 旧卡片：内置卡组的把状态按词面迁移；自定义卡组原样保留；
	// quiz / gre 是已下线的示例卡组，连同状态一起丢掉。
	var legacy []domain.Card
	if len(d.Cards) > 0 {
		byKey := make(map[string]string, len(cardsBuiltin))
		for _, c := range cardsBuiltin {
			byKey[cardKey(c.DeckID, c.Front)] = c.ID
		}
		for _, c := range d.Cards {
			if c.DeckID == "quiz" || c.DeckID == "gre" {
				delete(d.States, c.ID)
				continue
			}
			if !builtinIDs[c.DeckID] {
				legacy = append(legacy, c)
				continue
			}
			st, ok := d.States[c.ID]
			if !ok {
				continue
			}
			if id := byKey[cardKey(c.DeckID, c.Front)]; id != "" && id != c.ID {
				st.CardID = id
				d.States[id] = st
				delete(d.States, c.ID)
			}
		}
	}

	// 卡组：先保留存档里的顺序（去掉旧示例卡组），再补自定义与内置卡组。
	decks := make([]domain.Deck, 0, len(decksBuiltin)+len(d.Decks)+1)
	seen := make(map[string]bool, len(decksBuiltin)+len(d.Decks))
	for _, dk := range d.Decks {
		if dk.ID == "quiz" || dk.ID == "gre" || seen[dk.ID] {
			continue
		}
		seen[dk.ID] = true
		decks = append(decks, dk)
	}
	for _, c := range legacy {
		if c.DeckID == "" || seen[c.DeckID] {
			continue
		}
		seen[c.DeckID] = true
		decks = append(decks, domain.Deck{ID: c.DeckID, Name: c.DeckID, Mode: c.Mode})
	}
	for _, dk := range decksBuiltin {
		if seen[dk.ID] {
			for i := range decks {
				if decks[i].ID == dk.ID {
					decks[i].Name = dk.Name
					decks[i].Mode = dk.Mode
				}
			}
			continue
		}
		seen[dk.ID] = true
		decks = append(decks, dk)
	}

	cards := cardsBuiltin
	if len(legacy) > 0 {
		cards = append(append([]domain.Card(nil), cardsBuiltin...), legacy...)
	}
	d.Decks = decks
	d.Cards = cards
	return d
}

// cardExtra 把词条的附属信息（所属词书、音标、例句、考试标注）打包成卡片 Extra。
func cardExtra(bookID string, e dictionary.Entry) map[string]any {
	extra := map[string]any{"book": bookID}
	if e.IPA != "" {
		extra["ipa"] = e.IPA
	}
	if e.Example != "" {
		extra["example"] = e.Example
	}
	if ex, ok := dictionary.ExampleOf(e.Word); ok {
		extra["example"] = ex.En
		extra["example_zh"] = ex.Zh
	}
	if len(e.Tags) > 0 {
		tags := make([]any, len(e.Tags))
		for i, t := range e.Tags {
			tags[i] = t
		}
		extra["tags"] = tags
	}
	return extra
}

// tagsOf 读卡片上的考试标注（四级 / 六级 / 考研）。
func tagsOf(c domain.Card) []string {
	if c.Extra == nil {
		return nil
	}
	raw, ok := c.Extra["tags"].([]any)
	if !ok {
		if ss, ok := c.Extra["tags"].([]string); ok {
			return ss
		}
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// cardKey 是"卡组 + 词面"的去重键。
func cardKey(deckID, front string) string {
	return deckID + "\x00" + strings.ToLower(strings.TrimSpace(front))
}

// cardView 是"当前该学哪张卡 + 今日进度"的派生视图。
type cardView struct {
	exists   bool
	done     bool
	mode     domain.Mode
	cardID   string
	front    string
	back     string
	meaning  string
	explain  string
	examples []dictionary.Example
	forms    []string
	synonyms []string
	antonyms []string
	similar  []string
	ipa      string
	options  []string
	answer   int
	// 顶部进度：今天还剩多少（计划剩余与剩余卡数取小）。
	newRemaining    int
	reviewRemaining int
	newPlan         int
	reviewPlan      int
	remaining       int // 错题本模式下的剩余错题数
	deckName        string
	streak          int
	wrongMode       bool
}

func (v cardView) correct(chosen int) bool { return v.answer >= 0 && chosen == v.answer }

// planRemaining 返回今天计划里还剩多少：计划为 0 表示不限，按可用卡数；
// 否则取“计划剩余”与“可用卡数”的较小值。
func planRemaining(plan, done, available int) int {
	if plan <= 0 {
		return available
	}
	left := plan - done
	if left < 0 {
		left = 0
	}
	if available > left {
		available = left
	}
	return available
}

// planProgress 把剩余/计划格式化成 "60/200"；计划为 0（不限）时显示 "60/不限"。
func planProgress(remaining, plan int) string {
	if plan <= 0 {
		return fmt.Sprintf("%d/不限", remaining)
	}
	return fmt.Sprintf("%d/%d", remaining, plan)
}

// planDone 把已完成/计划格式化成 "140/200"；计划为 0（不限）时显示 "140/不限"。
func planDone(done, plan int) string {
	if plan <= 0 {
		return fmt.Sprintf("%d/不限", done)
	}
	return fmt.Sprintf("%d/%d", done, plan)
}

func Root(cx *core.Scope) core.Node {
	ui.SetAdapt(cx, ui.Adapt{Touch: ui.TouchAuto, Compact: ui.CompactAuto})

	// 改 app id 前的存档先搬过来：必须在 NewPersisted 之前，
	// 否则新存档已经建好，就分不清"没有旧存档"和"已经迁过了"。
	migrated := migrateLegacyStorage(cx.DataDir())

	store := core.NewPersisted(cx, storageKey, seedData(), core.PersistOptions{Version: dataVersion, Migrate: migrateData})
	// 应用存档里的外观选择：浅色、深色或跟随系统。
	cx.SetAppearance(appearanceOf(store.Get().Theme))
	screen := core.NewSignal(cx, "review")
	chosen := core.NewSignal(cx, -1)
	// detailTab 记录单词详情里当前选中的分类（例句/释义/词形变化…）。
	// 空字符串表示"用默认分类"（第一个有内容的，通常是例句）。
	detailTab := core.NewSignal(cx, "")
	wrongOnly := core.NewSignal(cx, false)
	selectedDay := core.NewSignal(cx, "")
	newLimit := core.NewSignal(cx, "")
	reviewLimit := core.NewSignal(cx, "")
	settingsMsg := core.NewSignal(cx, "")
	lookupInput := core.NewSignal(cx, "")
	lookupResult := core.NewSignal(cx, "")
	lookupMatches := core.NewSignalFunc(cx, []dictionary.Match(nil), nil)
	params := srs.Default()
	colors := ui.ColorsOf(cx)

	limitsOf := func(d AppData, now time.Time) session.Limits {
		s := d.Settings.Normalized()
		reviewed, newLearned, _ := stats.Today(d.Logs, now)
		return session.Limits{
			NewPerDay: s.DailyNew, ReviewPerDay: s.DailyReview,
			NewDone: newLearned, ReviewDone: reviewed,
		}
	}

	// wordPool 是当前卡组里的单词卡，作为四选一干扰项的候选池。
	// 只用本卡组，避免不同词书里同词不同义导致选项重复或答案错乱。
	wordPool := func(d AppData) []domain.Card {
		out := make([]domain.Card, 0)
		for _, c := range session.FilterByDeck(d.Cards, d.ActiveDeck) {
			if c.Mode == domain.ModeWord {
				out = append(out, c)
			}
		}
		return out
	}

	visibleCards := func(d AppData, wrong bool) []domain.Card {
		cards := session.FilterByDeck(d.Cards, d.ActiveDeck)
		if !wrong {
			return cards
		}
		ws := stats.WrongSet(d.Logs)
		out := make([]domain.Card, 0, len(cards))
		for _, c := range cards {
			if ws[c.ID] {
				out = append(out, c)
			}
		}
		return out
	}

	current := core.NewMemoFunc(cx, func() cardView {
		data := store.Get()
		now := time.Now()
		wrong := wrongOnly.Get()
		cards := visibleCards(data, wrong)
		s := data.Settings.Normalized()
		reviewed, newLearned, _ := stats.Today(data.Logs, now)
		// 错题本要立即复习，不受到期时间与新卡上限约束。
		queue := cards
		if !wrong {
			queue = session.BuildQueue(cards, data.States, now, limitsOf(data, now))
		}
		name := deckName(data, data.ActiveDeck)
		if wrong {
			name = "错题本"
		}
		v := cardView{deckName: name, streak: stats.Streak(data.Logs, now), wrongMode: wrong}
		if wrong {
			v.remaining = len(queue)
		} else {
			v.newPlan = s.DailyNew
			v.reviewPlan = s.DailyReview
			v.newRemaining = planRemaining(s.DailyNew, newLearned, session.FreshCount(cards, data.States))
			v.reviewRemaining = planRemaining(s.DailyReview, reviewed, session.DueCount(cards, data.States, now))
		}
		if len(queue) == 0 {
			v.done = true
			return v
		}
		c := queue[0]
		v.exists = true
		v.mode = c.Mode
		v.cardID = c.ID
		v.front = c.Front
		v.back = c.Back
		v.answer = -1
		if c.Mode == domain.ModeQuiz {
			v.options = quiz.Options(c)
			v.answer = quiz.AnswerIndex(c)
			v.explain = c.Back
		} else {
			// 单词卡：用其它单词释义自动生成四选一。
			v.options, v.answer = quiz.WordOptions(c, wordPool(data))
			v.meaning = c.Back
			v.explain = wordDetail(c.Front)
			v.ipa = ipaOf(c)
			v.examples = dictionary.ExamplesOf(c.Front)
			th := dictionary.ThesaurusOf(c.Front)
			v.synonyms = th.Synonyms
			v.antonyms = th.Antonyms
			v.forms = dictionary.FormsOf(c.Front)
			v.similar = dictionary.SimilarOf(c.Front)
		}
		v.remaining = len(queue)
		return v
	}, nil)
	// 自动发音：题目变化时朗读单词（仅单词卡、开关打开）。
	// Watch 只在值真正变化时回调，因此重绘不会重复朗读。
	core.Watch(cx, func() string {
		v := current.Get()
		if v.done || v.mode != domain.ModeWord || !store.Get().AutoSpeak {
			return ""
		}
		return v.front
	}, func(word string) {
		if word != "" {
			speakWord(cx, word)
		}
	})

	rate := func(rating domain.Rating) {
		data := store.Get()
		now := time.Now()
		wrong := wrongOnly.Get()
		queue := visibleCards(data, wrong)
		if !wrong {
			queue = session.BuildQueue(queue, data.States, now, limitsOf(data, now))
		}
		if len(queue) == 0 {
			return
		}
		c := queue[0]
		prev := data.States[c.ID]
		wasNew := prev.IsNew()
		if wasNew {
			prev.CardID = c.ID
		}
		next := params.Next(prev, rating, now)
		_ = store.Update(func(d AppData) AppData {
			states := make(map[string]domain.ReviewState, len(d.States)+1)
			for k, val := range d.States {
				states[k] = val
			}
			states[c.ID] = next
			d.States = states
			d.Logs = append(d.Logs, domain.ReviewLog{
				CardID: c.ID, DeckID: c.DeckID, RatedAt: now, Rating: rating, NewCard: wasNew,
			})
			// 按当前词书的已背次数记入该轮的正确率。
			round := d.ReciteCounts[c.DeckID]
			if round < 1 {
				round = 1
			}
			rs := append([]domain.RoundStat(nil), d.RoundStats[c.DeckID]...)
			for len(rs) < round {
				rs = append(rs, domain.RoundStat{})
			}
			rs[round-1].Total++
			if rating != domain.Again {
				rs[round-1].Correct++
			}
			rounds := make(map[string][]domain.RoundStat, len(d.RoundStats)+1)
			for k, v := range d.RoundStats {
				rounds[k] = v
			}
			rounds[c.DeckID] = rs
			d.RoundStats = rounds
			return d
		})
		chosen.Set(-1)
		detailTab.Set("")
	}

	goScreen := func(s string) {
		screen.Set(s)
		chosen.Set(-1)
		if s == "settings" {
			d := store.Get()
			newLimit.Set(fmt.Sprintf("%d", d.Settings.Normalized().DailyNew))
			reviewLimit.Set(fmt.Sprintf("%d", d.Settings.Normalized().DailyReview))
			settingsMsg.Set("")
		}
	}
	startWrong := func() { wrongOnly.Set(true); goScreen("review") }

	// 选择词书开始背：确保计数至少为 1，切到该词书并进入复习。
	selectBook := func(deck string) {
		_ = store.Update(func(d AppData) AppData {
			if d.ReciteCounts == nil {
				d.ReciteCounts = map[string]int{}
			}
			if d.ReciteCounts[deck] < 1 {
				d.ReciteCounts[deck] = 1
			}
			d.ActiveDeck = deck
			return d
		})
		wrongOnly.Set(false)
		chosen.Set(-1)
		goScreen("review")
	}
	// 再背一次：清空该词书的卡片进度（全部回到新卡），计数 +1，进入复习。
	reciteAgain := func(deck string) {
		_ = store.Update(func(d AppData) AppData {
			states := make(map[string]domain.ReviewState, len(d.States))
			for k, v := range d.States {
				states[k] = v
			}
			for _, c := range d.Cards {
				if c.DeckID == deck {
					delete(states, c.ID)
				}
			}
			d.States = states
			if d.ReciteCounts == nil {
				d.ReciteCounts = map[string]int{}
			}
			d.ReciteCounts[deck]++
			d.ActiveDeck = deck
			return d
		})
		wrongOnly.Set(false)
		chosen.Set(-1)
		goScreen("review")
	}
	// 刷新背诵次数：把该词书的计数清零。
	resetCount := func(deck string) {
		_ = store.Update(func(d AppData) AppData {
			if d.ReciteCounts != nil {
				d.ReciteCounts[deck] = 0
			}
			if d.RoundStats != nil {
				rounds := make(map[string][]domain.RoundStat, len(d.RoundStats))
				for k, v := range d.RoundStats {
					if k != deck {
						rounds[k] = v
					}
				}
				d.RoundStats = rounds
			}
			return d
		})
	}

	saveSettings := func() {
		n, err1 := strconv.Atoi(strings.TrimSpace(newLimit.Get()))
		r, err2 := strconv.Atoi(strings.TrimSpace(reviewLimit.Get()))
		if err1 != nil || err2 != nil {
			settingsMsg.Set("请输入数字")
			return
		}
		_ = store.Update(func(d AppData) AppData {
			d.Settings = domain.Settings{
				DailyNew:    clampInt(n, 0, 999),
				DailyReview: clampInt(r, 0, 9999),
			}
			return d
		})
		settingsMsg.Set("已保存")
	}

	// 切换外观：立即生效并写入存档，下次启动沿用。
	setTheme := func(name string) {
		name = normalizeTheme(name)
		_ = store.Update(func(d AppData) AppData {
			d.Theme = name
			return d
		})
		cx.SetAppearance(appearanceOf(name))
	}

	doLookup := func() {
		q := strings.TrimSpace(lookupInput.Get())
		if q == "" {
			lookupResult.Set("请输入单词或短语")
			lookupMatches.Set(nil)
			return
		}
		ms := dictionary.Lookup(q, 8)
		if len(ms) == 0 {
			lookupResult.Set("未找到「" + q + "」")
			lookupMatches.Set(nil)
			return
		}
		lookupMatches.Set(ms)
		lookupResult.Set(formatLookup(ms))
	}

	page := func(name string, then, els func(*core.Scope) core.Node) core.Node {
		return core.Show{When: func() bool { return screen.Get() == name }, Then: then, Else: els}
	}
	body := page("review",
		func(*core.Scope) core.Node { return reviewView(cx, current, chosen, detailTab, rate) },
		func(*core.Scope) core.Node {
			return page("books",
				func(*core.Scope) core.Node { return booksPage(cx, store, selectBook, reciteAgain, resetCount) },
				func(*core.Scope) core.Node {
					return page("wrong",
						func(*core.Scope) core.Node { return wrongPage(cx, store, startWrong) },
						func(*core.Scope) core.Node {
							return page("stats",
								func(*core.Scope) core.Node { return statsPage(cx, store, selectedDay) },
								func(*core.Scope) core.Node {
									return page("lookup",
										func(*core.Scope) core.Node {
											return lookupView(cx, lookupInput, lookupResult, lookupMatches, doLookup)
										},
										func(*core.Scope) core.Node {
											return settingsView(cx, store, newLimit, reviewLimit, settingsMsg, saveSettings, setTheme)
										},
									)
								},
							)
						},
					)
				},
			)
		},
	)

	return core.View{
		TestID: "root",
		Style: core.Style{
			FlexGrow: 1,
			// 正文文字可选中（原生长按/双击选词，拖动选连续词或汉字）；
			// 根节点不是选择区，所以点空白不会触发选中。
			UserSelect: core.UserSelectText,
			// 横屏/折叠屏时避开左右系统区域；背景仍铺满整个屏幕。
			PaddingEnv: core.EnvEdges{Left: core.EnvSafeArea, Right: core.EnvSafeArea},
		},
		StyleFunc: ui.Filled(colors.Background),
		Children: []core.Node{
			core.View{TestID: "content", Style: core.Style{
				FlexGrow: 1, Padding: core.Symmetric(12, 16), Gap: 10,
				// 顶部避开状态栏/刘海。
				PaddingEnv: core.EnvEdges{Top: core.EnvSafeArea},
			}, Children: []core.Node{
				core.Show{When: func() bool { return store.Err() != nil }, Then: func(*core.Scope) core.Node {
					return core.Text{Content: "存档读取失败，已改用空白词库。", TestID: "problem", StyleFunc: ui.Colored(colors.Danger)}
				}},
				core.Show{When: func() bool { return migrated > 0 }, Then: func(*core.Scope) core.Node {
					return core.Text{ContentFunc: func() string { return fmt.Sprintf("已从旧版本导入 %d 项数据", migrated) },
						Style: core.Style{FontSize: 13}, StyleFunc: ui.Colored(colors.Muted), TestID: "migrated"}
				}},
				// 复习页顶部：当前词书 + 换词书入口。
				core.Show{
					When: func() bool { return screen.Get() == "review" },
					Then: func(*core.Scope) core.Node {
						return core.View{Style: core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter}, Children: []core.Node{
							deckChip(cx, deckName(store.Get(), store.Get().ActiveDeck), "deck-current", func() bool { return true }, func() {}),
							ui.Button{Text: "换书", Variant: ui.ButtonGhost, TestID: "nav-books", OnPress: func() { goScreen("books") }},
							spacer(),
							ui.Button{Text: "统计", Variant: ui.ButtonGhost, TestID: "nav-stats", OnPress: func() { goScreen("stats") }},
							ui.Button{Text: "设置", Variant: ui.ButtonGhost, TestID: "nav-settings", OnPress: func() { goScreen("settings") }},
						}}
					},
				},
				body,
			}},
			tabBar(cx, screen, goScreen),
		},
	}
}

// tabBar 是原生分段式标签栏：当前页高亮。
func tabBar(cx *core.Scope, screen *core.Signal[string], goScreen func(string)) core.Node {
	tabs := []struct{ name, label, id string }{
		{"review", "单词", "nav-review"},
		{"wrong", "错题", "nav-wrong"},
		{"lookup", "查词", "nav-lookup"},
	}
	children := make([]core.Node, 0, len(tabs))
	for _, t := range tabs {
		name := t.name
		children = append(children, tabButton(cx, t.label, t.id, func() bool { return screen.Get() == name }, func() { goScreen(name) }))
	}
	return core.View{
		TestID: "tabbar",
		Style: core.Style{
			Direction: core.Row, Gap: 4, Padding: core.Symmetric(8, 12),
			Borders: core.Edges{Top: 1},
			// 底部避开手势条/导航栏，标签栏背景延伸到系统区域内。
			PaddingEnv: core.EnvEdges{Bottom: core.EnvSafeArea},
		},
		StyleFunc: func() core.Style {
			return core.Style{Background: colorsSurface(cx), BorderColor: colorsLine(cx)}
		},
		Children: children,
	}
}

func tabButton(cx *core.Scope, label, testID string, active func() bool, onPress func()) core.Node {
	colors := ui.ColorsOf(cx)
	return base.Button{
		TestID:   testID,
		Selected: active,
		OnPress:  func(core.PressEvent) { onPress() },
		StyleFunc: func() core.Style {
			s := core.Style{Padding: core.Symmetric(8, 8), CornerRadius: 8, FlexGrow: 1, AlignItems: core.AlignCenter}
			if active() {
				s.Background = colors.Accent()
			}
			return s
		},
		Children: []core.Node{core.Text{
			Content: label, Style: core.Style{FontSize: 14, FontWeight: core.FontWeightSemibold},
			StyleFunc: func() core.Style {
				if active() {
					return core.Style{Color: colors.OnAccent()}
				}
				return core.Style{Color: colors.Muted()}
			},
		}},
	}
}

// deckChip 是卡组切换 chip：当前卡组高亮。
func deckChip(cx *core.Scope, label, testID string, active func() bool, onPress func()) core.Node {
	colors := ui.ColorsOf(cx)
	return base.Button{
		TestID:   testID,
		Selected: active,
		OnPress:  func(core.PressEvent) { onPress() },
		StyleFunc: func() core.Style {
			// 词书名字可能很长：让 chip 可收缩、文字单行省略，避免把右侧的
			// 统计/设置挤出屏幕。
			s := core.Style{
				CornerRadius: 10, BorderWidth: 1, Padding: core.Symmetric(4, 12),
				MinWidth: core.Pt(0), FlexShrink: core.Shrink(1),
			}
			if active() {
				s.Background = colors.Accent()
				s.BorderColor = colors.Accent()
			} else {
				s.Background = colors.Surface()
				s.BorderColor = colors.Line()
			}
			return s
		},
		Children: []core.Node{core.Text{
			Content: label, MaxLines: 1, Style: core.Style{FontSize: 12}, TestID: testID + "-label",
			StyleFunc: func() core.Style {
				if active() {
					return core.Style{Color: colors.OnAccent()}
				}
				return core.Style{Color: colors.Muted()}
			},
		}},
	}
}

// reviewView 是复习页：进度 chips + 一张大卡片（题干 + 四行选项 / 判分反馈）。
func reviewView(cx *core.Scope, current *core.Memo[cardView], chosen *core.Signal[int], detailTab *core.Signal[string], rate func(domain.Rating)) core.Node {
	return core.View{Style: core.Style{FlexGrow: 1, Gap: 16, Direction: core.Column}, Children: []core.Node{
		core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{
			core.Show{When: func() bool { return current.Get().wrongMode }, Then: func(*core.Scope) core.Node {
				return chip(cx, "chip-wrong-remaining", func() string { return fmt.Sprintf("错题剩余 %d", current.Get().remaining) })
			}},
			core.Show{When: func() bool { return !current.Get().wrongMode }, Then: func(*core.Scope) core.Node {
				return chip(cx, "chip-new-remaining", func() string {
					v := current.Get()
					return fmt.Sprintf("新词剩余 %s", planProgress(v.newRemaining, v.newPlan))
				})
			}},
			core.Show{When: func() bool { return !current.Get().wrongMode }, Then: func(*core.Scope) core.Node {
				return chip(cx, "chip-review-remaining", func() string {
					v := current.Get()
					return fmt.Sprintf("复习剩余 %s", planProgress(v.reviewRemaining, v.reviewPlan))
				})
			}},
			chip(cx, "chip-streak", func() string { return fmt.Sprintf("连续 %d 天", current.Get().streak) }),
		}},
		core.Show{
			When: func() bool { return current.Get().done },
			Then: func(*core.Scope) core.Node { return doneView(cx) },
			Else: func(*core.Scope) core.Node {
				return reviewCard(cx, current, chosen, detailTab, rate)
			},
		},
	}}

}

// reviewCard 是背单词的主界面：单词与音标居中，选项两列排布；
// 选完后整页换成词条详情（释义、例句、词形变化、近反义词、发音相近）。
func reviewCard(cx *core.Scope, current *core.Memo[cardView], chosen *core.Signal[int], detailTab *core.Signal[string], rate func(domain.Rating)) core.Node {
	colors := ui.ColorsOf(cx)
	answered := func() bool { return chosen.Get() >= 0 }
	head := core.View{
		Style: core.Style{Direction: core.Column, AlignItems: core.AlignCenter, Gap: 6, Padding: core.Edges{Top: 8}},
		Children: []core.Node{
			core.Text{ContentFunc: func() string { return current.Get().front },
				Style: core.Style{FontSize: 32, FontWeight: core.FontWeightBold}, StyleFunc: ui.Colored(colors.Text), TestID: "question"},
			core.Show{When: func() bool { return current.Get().mode == domain.ModeWord }, Then: func(cx *core.Scope) core.Node {
				return core.View{Style: core.Style{Direction: core.Row, Gap: 6, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, Children: []core.Node{
					core.Text{ContentFunc: func() string {
						if ipa := current.Get().ipa; ipa != "" {
							return "/" + ipa + "/"
						}
						return ""
					}, Style: core.Style{FontSize: 16}, StyleFunc: ui.Colored(colors.Muted), TestID: "ipa"},
					ui.Button{Text: "🔊", Variant: ui.ButtonGhost, TestID: "speak",
						OnPress: func() { speakWord(cx, current.Get().front) }},
				}}
			}},
			core.Show{When: answered, Then: func(*core.Scope) core.Node {
				return core.View{Style: core.Style{Direction: core.Row, Gap: 12, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter}, Children: []core.Node{
					resultText(cx, current, chosen, 16),
					primaryButton("继续", "next", func() {
						if current.Get().correct(chosen.Get()) {
							rate(domain.Good)
						} else {
							rate(domain.Again)
						}
					}),
				}}
			}},
		},
	}
	body := core.Scroll{HideIndicator: true, Style: core.Style{FlexGrow: 1}, Children: []core.Node{
		core.View{Style: core.Style{Gap: 14, Padding: core.Edges{Top: 10, Bottom: 16}}, Children: []core.Node{
			core.Show{
				When: func() bool { return !answered() },
				Then: func(*core.Scope) core.Node { return optionsList(cx, current, chosen) },
				Else: func(*core.Scope) core.Node { return feedback(cx, current, detailTab) },
			},
		}},
	}}
	return core.View{Style: core.Style{FlexGrow: 1, Gap: 10}, Children: []core.Node{head, body}}
}

type option struct {
	idx  int
	text string
}

// optionsList 渲染四行选项（四选一）。Each 保证卡片切换时选项文本会就地刷新。
func optionsList(cx *core.Scope, current *core.Memo[cardView], chosen *core.Signal[int]) core.Node {
	items := func() []option {
		opts := current.Get().options
		out := make([]option, len(opts))
		for i, s := range opts {
			out[i] = option{idx: i, text: s}
		}
		return out
	}
	row := func(_ *core.Scope, item func() option, _ func() int) core.Node {
		o := item()
		return optionRow(cx, o.idx, func() string { return item().text }, func() { chosen.Set(item().idx) })
	}
	return core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 10}, Children: []core.Node{
		core.Each(items, func(o option) int { return o.idx }, row),
	}}
}

func optionRow(cx *core.Scope, idx int, text func() string, onPress func()) core.Node {
	colors := ui.ColorsOf(cx)
	return base.Button{
		TestID:  fmt.Sprintf("option-%d", idx),
		OnPress: func(core.PressEvent) { onPress() },
		Style: core.Style{
			Width:       core.Pct(48),
			MinHeight:   core.Pt(96),
			BorderWidth: 1, CornerRadius: 12,
			Padding: core.Symmetric(12, 12), AlignItems: core.AlignStart, JustifyContent: core.JustifyCenter,
		},
		StyleFunc: func() core.Style {
			return core.Style{
				Background: colors.Background(), BorderColor: colors.Line(),
				Active: &core.Style{Background: colors.Surface()},
			}
		},
		Children: []core.Node{core.Text{
			ContentFunc: func() string { return optionLabel(idx, text()) },
			Style:       core.Style{FontSize: 16}, StyleFunc: ui.Colored(colors.Text),
		}},
	}
}

// resultText 是"答对了 / 答错了"这一行（正确答案就在下方详情里，这里不再重复）。
func resultText(cx *core.Scope, current *core.Memo[cardView], chosen *core.Signal[int], size float32) core.Node {
	colors := ui.ColorsOf(cx)
	text := func() string {
		if current.Get().correct(chosen.Get()) {
			return "✓ 答对了"
		}
		return "✗ 答错了"
	}
	color := func() core.Color {
		if current.Get().correct(chosen.Get()) {
			return colors.Up()
		}
		return colors.Danger()
	}
	return core.Text{ContentFunc: text,
		Style:     core.Style{FontSize: core.Points(size), FontWeight: core.FontWeightSemibold},
		StyleFunc: func() core.Style { return core.Style{Color: color()} }, TestID: "result"}
}

// feedback 显示解析与"继续"：释义、例句始终平铺；
// 词形变化/近义词/反义词/发音相近做成一排按钮，点哪个显示哪个。
func feedback(cx *core.Scope, current *core.Memo[cardView], detailTab *core.Signal[string]) core.Node {
	colors := ui.ColorsOf(cx)
	meaning := func() string { return current.Get().meaning }

	// effKey 是关联分类里当前生效的那个：优先用户点选且存在的，否则取第一个。
	effKey := func() string {
		tabs := wordTabs(current.Get())
		if len(tabs) == 0 {
			return ""
		}
		sel := detailTab.Get()
		for _, t := range tabs {
			if t.Key == sel {
				return sel
			}
		}
		return tabs[0].Key
	}

	// 关联分类按钮（只显示当前词有内容的分类）。
	chips := make([]core.Node, 0, 4)
	for _, t := range wordTabs(current.Get()) {
		key := t.Key
		chips = append(chips, detailTabChip(cx, t.Title, "detail-tab-"+key,
			func() bool { return effKey() == key },
			func() { detailTab.Set(key) }))
	}

	section := func(key, title string) core.Node {
		return core.Show{
			When: func() bool { return effKey() == key },
			Then: func(*core.Scope) core.Node {
				return detailCard(cx, title, func() string { return wordTabText(current.Get(), key) }, key, colors.Text)
			},
		}
	}

	children := []core.Node{
		// 1) 本词释义（平铺）
		core.Show{When: func() bool { return meaning() != "" }, Then: func(*core.Scope) core.Node {
			return detailCard(cx, "释义", meaning, "meaning", colors.Text)
		}},
		// 2) 例句（平铺）
		core.Show{When: func() bool { return len(current.Get().examples) > 0 }, Then: func(*core.Scope) core.Node {
			return detailCard(cx, "例句", func() string { return exampleText(current.Get().examples) }, "examples", colors.Text)
		}},
		// 3) 关联分类：一排按钮 + 选中内容
		core.Show{When: func() bool { return len(chips) > 0 }, Then: func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8}, Children: chips}
		}},
		core.Show{When: func() bool { return len(chips) > 0 }, Then: func(*core.Scope) core.Node {
			return core.View{Style: core.Style{Gap: 10}, Children: []core.Node{
				section("forms", "词形变化"),
				section("synonyms", "近义词"),
				section("antonyms", "反义词"),
				section("similar", "发音相近"),
			}}
		}},
	}
	return core.View{Style: core.Style{Gap: 10}, Children: children}
}

// wordTab 是详情里「词形变化/近义词/反义词/发音相近」的一个分类。
type wordTab struct {
	Key   string
	Title string
}

// wordTabs 返回当前词有内容的关联分类，按展示顺序排列。
func wordTabs(v cardView) []wordTab {
	var ts []wordTab
	if len(v.forms) > 0 {
		ts = append(ts, wordTab{Key: "forms", Title: "词形变化"})
	}
	if len(v.synonyms) > 0 {
		ts = append(ts, wordTab{Key: "synonyms", Title: "近义词"})
	}
	if len(v.antonyms) > 0 {
		ts = append(ts, wordTab{Key: "antonyms", Title: "反义词"})
	}
	if len(v.similar) > 0 {
		ts = append(ts, wordTab{Key: "similar", Title: "发音相近"})
	}
	return ts
}

// wordTabText 返回某个关联分类的正文。
func wordTabText(v cardView, key string) string {
	switch key {
	case "forms":
		return relatedText(v.forms)
	case "synonyms":
		return relatedText(v.synonyms)
	case "antonyms":
		return relatedText(v.antonyms)
	case "similar":
		return relatedText(v.similar)
	}
	return ""
}

// detailTabChip 是详情里的一枚分类按钮：选中为强调色实心，未选中为浅色描边。
func detailTabChip(cx *core.Scope, title, testID string, selected func() bool, onPress func()) core.Node {
	colors := ui.ColorsOf(cx)
	return base.Button{
		TestID:   testID,
		Selected: selected,
		OnPress:  func(core.PressEvent) { onPress() },
		Style:    core.Style{CornerRadius: 999, BorderWidth: 1, Padding: core.Symmetric(6, 14)},
		StyleFunc: func() core.Style {
			if selected() {
				return core.Style{Background: colors.Accent(), BorderColor: colors.Accent()}
			}
			return core.Style{Background: colors.Surface(), BorderColor: colors.Line()}
		},
		Children: []core.Node{core.Text{
			Content: title,
			Style:   core.Style{FontSize: 13, FontWeight: core.FontWeightSemibold},
			StyleFunc: func() core.Style {
				if selected() {
					return core.Style{Color: colors.OnAccent()}
				}
				return core.Style{Color: colors.Muted()}
			},
		}},
	}
}

// detailCard 是详情里的一个小节：标题 + 正文。
func detailCard(cx *core.Scope, title string, body func() string, testID string, ink func() core.Color) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		Style: core.Style{
			CornerRadius: 12, BorderWidth: 1, Padding: core.All(12), Gap: 6,
		},
		StyleFunc: func() core.Style {
			return core.Style{Background: colors.Background(), BorderColor: colors.Line()}
		},
		Children: []core.Node{
			core.Text{Content: title, Style: core.Style{FontSize: 12, FontWeight: core.FontWeightSemibold}, StyleFunc: ui.Colored(colors.Muted)},
			core.Text{ContentFunc: body, Style: core.Style{FontSize: 14}, StyleFunc: ui.Colored(ink), TestID: testID},
		},
	}
}

// exampleText 把例句排成"英文 + 中文"两行一组。
func exampleText(exs []dictionary.Example) string {
	var lines []string
	for _, ex := range exs {
		lines = append(lines, ex.En)
		if ex.Zh != "" {
			lines = append(lines, ex.Zh)
		}
	}
	return strings.Join(lines, "\n")
}

// relatedText 把相关词排成"单词：释义"逐行。
func relatedText(words []string) string {
	var lines []string
	for _, w := range words {
		m := shortMeaning(dictionary.RelatedMeaning(w))
		if m == "" {
			continue
		}
		lines = append(lines, w+"："+m)
	}
	return strings.Join(lines, "\n")
}

// detailCopyText 是答题反馈里"复制"按钮写进剪贴板的内容。
func detailCopyText(v cardView) string {
	parts := []string{v.front}
	if v.meaning != "" {
		parts = append(parts, v.meaning)
	}
	if v.back != "" {
		parts = append(parts, v.back)
	}
	if v.explain != "" {
		parts = append(parts, v.explain)
	}
	return strings.Join(parts, "\n")
}

// speakWord 用系统 TTS 朗读单词（离线，各平台原生）。
//
// 先请求英音；若这台机器没装英语语音（SpeakLanguageUnavailable，常见于
// 只装了中文 SAPI 的 Windows），退回平台默认语音再试一次，至少能出声，
// 而不是静默失败。
func speakWord(cx *core.Scope, word string) {
	word = strings.TrimSpace(word)
	if word == "" {
		return
	}
	var try func(v core.Voice)
	try = func(v core.Voice) {
		_ = cx.Speak(word, v, func(_ bool, err error) {
			if err == core.SpeakLanguageUnavailable && v.Lang != "" {
				try(core.Voice{Rate: v.Rate})
			}
		})
	}
	try(core.Voice{Lang: "en-US", Rate: 0.9})
}

func primaryButton(label, testID string, onPress func()) core.Node {
	return core.View{Style: core.Style{Direction: core.Row}, Children: []core.Node{
		ui.Button{Text: label, Variant: ui.ButtonPrimary, TestID: testID, OnPress: onPress},
	}}
}

func wrongPage(cx *core.Scope, store *core.Persisted[AppData], startWrong func()) core.Node {
	colors := ui.ColorsOf(cx)
	wrongCards := func() []domain.Card {
		d := store.Get()
		ws := stats.WrongSet(d.Logs)
		out := make([]domain.Card, 0)
		for _, c := range d.Cards {
			if ws[c.ID] {
				out = append(out, c)
			}
		}
		return out
	}
	row := func(_ *core.Scope, item func() domain.Card, _ func() int) core.Node {
		return core.Text{
			ContentFunc: func() string {
				c := item()
				return "· " + c.Front + "  （" + deckName(store.Get(), c.DeckID) + "）"
			},
			Style: core.Style{FontSize: 15}, StyleFunc: ui.Colored(colors.Text),
		}
	}
	return pageFrame(cx, "错题本", func() []core.Node {
		return []core.Node{
			core.Show{
				When: func() bool { return len(wrongCards()) == 0 },
				Then: func(*core.Scope) core.Node {
					return core.Text{Content: "暂无错题，去刷题吧。", Style: core.Style{FontSize: 14}, StyleFunc: ui.Colored(colors.Muted), TestID: "wrong-empty"}
				},
				Else: func(*core.Scope) core.Node {
					return core.View{Style: core.Style{Gap: 12}, Children: []core.Node{
						core.Text{ContentFunc: func() string { return fmt.Sprintf("共 %d 道错题", len(wrongCards())) }, Style: core.Style{FontSize: 13}, StyleFunc: ui.Colored(colors.Muted), TestID: "wrong-count"},
						core.Scroll{HideIndicator: true, Style: core.Style{FlexGrow: 1}, Children: []core.Node{
							core.Each(wrongCards, func(c domain.Card) string { return c.ID }, row),
						}},
						primaryButton("开始复习错题", "start-wrong", startWrong),
					}}
				},
			},
		}
	})
}

func statsPage(cx *core.Scope, store *core.Persisted[AppData], selectedDay *core.Signal[string]) core.Node {
	colors := ui.ColorsOf(cx)

	months := func() []stats.Month {
		return stats.Calendar(store.Get().Logs, time.Now(), 6)
	}

	// 顶部四张卡：今日复习 / 今日新学 / 今日错误 / 连续天数。
	todayStats := func() (int, int, int, int) {
		d := store.Get()
		now := time.Now()
		r, n, w := stats.Today(d.Logs, now)
		return r, n, w, stats.Streak(d.Logs, now)
	}

	// 选中某天的详情文字。
	detail := func() string {
		key := selectedDay.Get()
		if key == "" {
			return "点任意一天查看当天复习量"
		}
		day, err := time.ParseInLocation("2006-01-02", key, time.Now().Location())
		if err != nil {
			return ""
		}
		r, n, w := stats.Today(store.Get().Logs, day.Add(12*time.Hour))
		return fmt.Sprintf("%d月%d日 · 复习 %d · 新学 %d · 错误 %d", int(day.Month()), day.Day(), r, n, w)
	}

	// 每周先按实际宽度算出统一的整数格子宽度，避免 7 列均分时
	// 小数像素交替取整（有的 48、有的 47）导致方块大小不一。
	weekWidth := core.NewSignal(cx, core.Points(0))
	cellLen := func() core.Length {
		w := weekWidth.Get()
		if w <= 0 {
			return core.Length{} // 首帧宽度未知，先由 flex 均分。
		}
		n := float32(math.Floor(float64((w - 6*3) / 7)))
		if n < 1 {
			n = 1
		}
		return core.Pt(core.Points(n))
	}
	cellFlex := func(st *core.Style) {
		if cw := cellLen(); cw.IsAuto() {
			st.FlexGrow, st.FlexShrink, st.FlexBasis = 1, core.Shrink(1), core.Pt(0)
		} else {
			st.Width = cw
			st.FlexGrow, st.FlexShrink = 0, core.NoShrink
		}
	}
	row := func(cells []core.Node) core.Node {
		return core.View{
			Style: core.Style{Direction: core.Row, Gap: 3},
			OnLayout: func(b core.Bounds) {
				weekWidth.Set(core.Points(b.Size.Width))
			},
			Children: cells,
		}
	}

	// 一个月块：标题 + 星期头 + 周网格。
	monthBlock := func(m stats.Month) core.Node {
		weekHead := row([]core.Node{
			dayHead(cx, "一", cellFlex), dayHead(cx, "二", cellFlex), dayHead(cx, "三", cellFlex), dayHead(cx, "四", cellFlex),
			dayHead(cx, "五", cellFlex), dayHead(cx, "六", cellFlex), dayHead(cx, "日", cellFlex),
		})
		weekNodes := make([]core.Node, 0, len(m.Weeks))
		for _, wk := range m.Weeks {
			week := wk
			cells := make([]core.Node, 0, 7)
			for _, c := range week {
				cell := c
				cells = append(cells, dayCell(cx, cell, selectedDay, func() bool {
					return cell.Valid() && selectedDay.Get() == cell.Day.Format("2006-01-02")
				}, cellFlex))
			}
			weekNodes = append(weekNodes, row(cells))
		}
		return core.View{Style: core.Style{Gap: 6}, Children: append([]core.Node{
			core.Text{Content: fmt.Sprintf("%d 年 %d 月", m.Year, int(m.Mon)), Style: core.Style{FontSize: 14, FontWeight: core.FontWeightSemibold}, StyleFunc: ui.Colored(colors.Text)},
			weekHead,
		}, weekNodes...)}
	}

	monthNodes := func() []core.Node {
		ms := months()
		out := make([]core.Node, 0, len(ms))
		for _, m := range ms {
			out = append(out, monthBlock(m))
		}
		return out
	}

	return pageFrame(cx, "统计", func() []core.Node {
		return []core.Node{
			core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{
				statCard(cx, "今日复习", "stat-reviews", func() string { r, _, _, _ := todayStats(); return fmt.Sprintf("%d", r) }),
				statCard(cx, "今日新学", "stat-new", func() string { _, n, _, _ := todayStats(); return fmt.Sprintf("%d", n) }),
				statCard(cx, "今日错误", "stat-wrong", func() string { _, _, w, _ := todayStats(); return fmt.Sprintf("%d", w) }),
				statCard(cx, "连续天数", "stat-streak", func() string { _, _, _, s := todayStats(); return fmt.Sprintf("%d", s) }),
			}},
			core.Text{ContentFunc: func() string {
				r, n, _, _ := todayStats()
				s := store.Get().Settings.Normalized()
				return fmt.Sprintf("今日计划：新词 %s · 复习 %s", planDone(n, s.DailyNew), planDone(r, s.DailyReview))
			}, Style: core.Style{FontSize: 13}, StyleFunc: ui.Colored(colors.Muted), TestID: "today-plan"},
			core.Text{ContentFunc: detail, Style: core.Style{FontSize: 13}, StyleFunc: ui.Colored(colors.Muted), TestID: "day-detail"},
			core.Scroll{HideIndicator: true, TestID: "stats-scroll", Style: core.Style{FlexGrow: 1}, Children: []core.Node{
				core.View{Style: core.Style{Gap: 18}, Children: monthNodes()},
			}},
			legendRow(cx),
		}
	})
}

// dayHead 是星期表头的一格。
func dayHead(cx *core.Scope, label string, cellFlex func(*core.Style)) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		StyleFunc: func() core.Style {
			s := core.Style{AlignItems: core.AlignCenter}
			cellFlex(&s)
			return s
		},
		Children: []core.Node{
			core.Text{Content: label, Style: core.Style{FontSize: 10}, StyleFunc: ui.Colored(colors.Faint)},
		}}
}

// dayCell 是日历里的一天：按复习量上色，可点击查看详情。
func dayCell(cx *core.Scope, d stats.Day, selectedDay *core.Signal[string], selected func() bool, cellFlex func(*core.Style)) core.Node {
	colors := ui.ColorsOf(cx)
	if !d.Valid() {
		// 补白格与日期格同宽同边框，边框色与页面背景一致，视觉上不可见。
		return core.View{StyleFunc: func() core.Style {
			s := core.Style{Height: core.Pt(30), BorderWidth: 3, BorderColor: colors.Background()}
			cellFlex(&s)
			return s
		}}
	}
	key := d.Day.Format("2006-01-02")
	level := stats.Level(d.Reviews)
	return base.Button{
		TestID:   "day-" + key,
		OnPress:  func(core.PressEvent) { selectedDay.Set(key) },
		Selected: selected,
		StyleFunc: func() core.Style {
			// 边框宽度始终为 3。未选中时边框色与格子底色相同（不可见），
			// 选中时显示主色描边、浅主色底和加粗文字，既醒目又不改变尺寸。
			bg := heatColor(cx, level)
			s := core.Style{
				Height: core.Pt(30), CornerRadius: 5,
				BorderWidth: 3, BorderColor: bg,
				AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
				Background: bg,
			}
			cellFlex(&s)
			if selected() {
				s.Background = ui.Mix(bg, colors.AccentFill(), 0.18)
				s.BorderColor = colors.Accent()
			}
			return s
		},
		Children: []core.Node{core.Text{
			Content: fmt.Sprintf("%d", d.DayOfMonth),
			Style:   core.Style{FontSize: 10},
			StyleFunc: func() core.Style {
				if selected() {
					if level >= 4 {
						return core.Style{Color: colors.OnAccent(), FontWeight: core.FontWeightSemibold}
					}
					return core.Style{Color: colors.Accent(), FontWeight: core.FontWeightSemibold}
				}
				if level >= 4 {
					return core.Style{Color: colors.OnAccent()}
				}
				return core.Style{Color: colors.Text()}
			},
		}},
	}
}

// heatColor 把热力等级映射到背景色：5 档逐级加深，每档都有明显色差。
func heatColor(cx *core.Scope, level int) core.Color {
	colors := ui.ColorsOf(cx)
	switch level {
	case 0:
		return colors.Inset()
	case 1:
		return ui.Mix(colors.Background(), colors.AccentFill(), 0.20)
	case 2:
		return ui.Mix(colors.Background(), colors.AccentFill(), 0.42)
	case 3:
		return ui.Mix(colors.Background(), colors.AccentFill(), 0.68)
	default:
		return colors.AccentFill()
	}
}

// legendRow 是"少 → 多"的图例。
func legendRow(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	box := func(level int) core.Node {
		return core.View{
			TestID:    fmt.Sprintf("legend-%d", level),
			Style:     core.Style{Width: core.Pt(12), Height: core.Pt(12), CornerRadius: 3},
			StyleFunc: ui.Filled(func() core.Color { return heatColor(cx, level) }),
		}
	}
	return core.View{Style: core.Style{Direction: core.Row, Gap: 4, AlignItems: core.AlignCenter}, Children: []core.Node{
		core.Text{Content: "少", Style: core.Style{FontSize: 10}, StyleFunc: ui.Colored(colors.Faint)},
		box(0), box(1), box(2), box(3), box(4),
		core.Text{Content: "多", Style: core.Style{FontSize: 10}, StyleFunc: ui.Colored(colors.Faint)},
	}}
}

// statCard 是统计页的大数字卡片。
func statCard(cx *core.Scope, label, testID string, value func() string) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		TestID: testID,
		Style: core.Style{
			FlexGrow: 1, CornerRadius: 12,
			BorderWidth: 1, Padding: core.All(10), Gap: 4, AlignItems: core.AlignCenter,
		},
		StyleFunc: func() core.Style {
			return core.Style{Background: colors.Surface(), BorderColor: colors.Line()}
		},
		Children: []core.Node{
			core.Text{ContentFunc: value, Style: core.Style{FontSize: 24, FontWeight: core.FontWeightBold}, StyleFunc: ui.Colored(colors.Text), TestID: testID + "-value"},
			core.Text{Content: label, Style: core.Style{FontSize: 11}, StyleFunc: ui.Colored(colors.Muted)},
		}}
}

// lookupView 是查词页：本地查单词/短语，标注 CET4 / CET6 / 考研。
// 每条结果各自渲染成卡片，发音按钮紧跟在音标后面。
func lookupView(cx *core.Scope, input, result *core.Signal[string], matches *core.Signal[[]dictionary.Match], run func()) core.Node {
	colors := ui.ColorsOf(cx)
	return pageFrame(cx, "查词", func() []core.Node {
		return []core.Node{
			core.Text{Content: "输入单词或短语（支持中文反查）", Style: core.Style{FontSize: 13}, StyleFunc: ui.Colored(colors.Muted)},
			ui.Input{
				Value:       func() string { return input.Get() },
				OnChange:    func(s string) { input.Set(s) },
				Placeholder: "例如 abandon / on account of / 放弃",
				TestID:      "lookup-input",
				Style:       core.Style{FontSize: 15},
			},
			core.View{Style: core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter}, Children: []core.Node{
				ui.Button{Text: "查询", Variant: ui.ButtonPrimary, TestID: "lookup-run", OnPress: run},
				ui.Button{Text: "复制", Variant: ui.ButtonGhost, TestID: "lookup-copy", OnPress: func() {
					if txt := strings.TrimSpace(result.Get()); txt != "" {
						cx.SetClipboard(txt)
					}
				}},
				ui.Button{Text: "粘贴", Variant: ui.ButtonGhost, TestID: "lookup-paste", OnPress: func() {
					cx.ReadClipboard(func(text string) {
						if t := strings.TrimSpace(text); t != "" {
							input.Set(t)
							result.Set("")
							matches.Set(nil)
						}
					})
				}},
			}},
			core.Scroll{HideIndicator: true, Style: core.Style{FlexGrow: 1}, Children: []core.Node{
				core.Show{
					When: func() bool { return len(matches.Get()) == 0 },
					Then: func(*core.Scope) core.Node {
						return core.Text{ContentFunc: func() string { return result.Get() }, Style: core.Style{FontSize: 15}, StyleFunc: ui.Colored(colors.Text), TestID: "lookup-result"}
					},
					Else: func(*core.Scope) core.Node {
						return core.View{Style: core.Style{Gap: 12}, Children: []core.Node{
							core.Each(
								func() []dictionary.Match { return matches.Get() },
								func(m dictionary.Match) string { return m.Word + "|" + m.Book },
								func(cx *core.Scope, item func() dictionary.Match, index func() int) core.Node {
									return lookupMatchCard(cx, item, index)
								},
							),
						}}
					},
				},
			}},
		}
	})
}

// lookupMatchCard 是一条查词结果：单词、音标、发音按钮、标签、释义与详细词条。
func lookupMatchCard(cx *core.Scope, item func() dictionary.Match, index func() int) core.Node {
	colors := ui.ColorsOf(cx)
	idx := index()
	// 标题行：单词、音标、紧跟在音标后的发音按钮、词书标签。
	head := core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8, AlignItems: core.AlignCenter}, Children: []core.Node{
		core.Text{ContentFunc: func() string { return item().Word }, Style: core.Style{FontSize: 18, FontWeight: core.FontWeightSemibold}, StyleFunc: ui.Colored(colors.Text), TestID: fmt.Sprintf("lookup-word-%d", idx)},
		core.Show{When: func() bool { return item().IPA != "" }, Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: func() string { return "/" + item().IPA + "/" }, Style: core.Style{FontSize: 14}, StyleFunc: ui.Colored(colors.Muted), TestID: fmt.Sprintf("lookup-ipa-%d", idx)}
		}},
		ui.Button{Text: "🔊 发音", Variant: ui.ButtonGhost, TestID: fmt.Sprintf("lookup-speak-%d", idx), OnPress: func() { speakWord(cx, item().Word) }},
		core.Show{When: func() bool { return item().Tag != "" }, Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: func() string { return "[" + item().Tag + "]" }, Style: core.Style{FontSize: 13}, StyleFunc: ui.Colored(colors.Accent), TestID: fmt.Sprintf("lookup-tag-%d", idx)}
		}},
	}}
	detail := func() string {
		m := item()
		return detailText(m.Examples, m.Thesaurus, m.Similar, m.Forms)
	}
	return core.View{
		TestID: fmt.Sprintf("lookup-item-%d", idx),
		Style:  core.Style{CornerRadius: 12, BorderWidth: 1, Padding: core.All(14), Gap: 6},
		StyleFunc: func() core.Style {
			return core.Style{Background: colors.Surface(), BorderColor: colors.Line()}
		},
		Children: []core.Node{
			head,
			core.Text{ContentFunc: func() string { return item().Meaning }, Style: core.Style{FontSize: 15}, StyleFunc: ui.Colored(colors.Text), TestID: fmt.Sprintf("lookup-meaning-%d", idx)},
			core.Show{When: func() bool { return detail() != "" }, Then: func(*core.Scope) core.Node {
				return core.Text{ContentFunc: detail, Style: core.Style{FontSize: 13}, StyleFunc: ui.Colored(colors.Muted), TestID: fmt.Sprintf("lookup-detail-%d", idx)}
			}},
		},
	}
}

// formatLookup 把查词结果格式化成多行文本（含 CET 标注、多例句、近反义词、
// 发音相近词与词形变化）。
func formatLookup(ms []dictionary.Match) string {
	var b strings.Builder
	for i, m := range ms {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(m.Word)
		if m.IPA != "" {
			b.WriteString(" /" + m.IPA + "/")
		}
		if m.Tag != "" {
			b.WriteString(" [" + m.Tag + "]")
		}
		b.WriteString("\n" + m.Meaning)
		if d := detailText(m.Examples, m.Thesaurus, m.Similar, m.Forms); d != "" {
			b.WriteString("\n" + d)
		}
	}
	return b.String()
}

func settingsView(cx *core.Scope, store *core.Persisted[AppData], newLimit, reviewLimit, settingsMsg *core.Signal[string], save func(), setTheme func(string)) core.Node {
	colors := ui.ColorsOf(cx)
	return pageFrame(cx, "设置", func() []core.Node {
		return []core.Node{
			inputRow(cx, "每日新词上限", "new-input", newLimit),
			inputRow(cx, "每日复习上限", "review-input", reviewLimit),
			core.View{Style: core.Style{Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter}, Children: []core.Node{
				ui.Button{Text: "保存", Variant: ui.ButtonPrimary, TestID: "settings-save", OnPress: save},
				core.Text{ContentFunc: func() string { return settingsMsg.Get() }, Style: core.Style{FontSize: 13}, StyleFunc: ui.Colored(colors.Muted), TestID: "settings-msg"},
			}},
			toggleRow(cx, "换题自动发音", "auto-speak",
				func() bool { return store.Get().AutoSpeak },
				func() {
					_ = store.Update(func(d AppData) AppData { d.AutoSpeak = !d.AutoSpeak; return d })
				}),
			themeRow(cx, func() string { return store.Get().Theme }, setTheme),
			updateRow(cx),
			core.Text{Content: "0 表示不限制。", Style: core.Style{FontSize: 12}, StyleFunc: ui.Colored(colors.Muted)},
		}
	})
}

// updateRow 是版本信息与「检查更新」入口：
// 检查、下载与安装都交给 NSGo 的更新器（GitHub Release + 国内镜像）。
func updateRow(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	version := func() string {
		if v := core.App().Version; v != "" {
			return "v" + v
		}
		return "开发版"
	}
	return core.View{
		Style: core.Style{
			Direction: core.Row, Gap: 12, AlignItems: core.AlignCenter,
			CornerRadius: 12, BorderWidth: 1, Padding: core.Symmetric(12, 16),
		},
		StyleFunc: func() core.Style {
			return core.Style{Background: colors.Surface(), BorderColor: colors.Line()}
		},
		Children: []core.Node{
			core.Text{Content: "版本", Style: core.Style{FontSize: 15}, StyleFunc: ui.Colored(colors.Text)},
			core.Text{ContentFunc: version, Style: core.Style{FontSize: 13}, StyleFunc: ui.Colored(colors.Muted), TestID: "app-version"},
			spacer(),
			ui.Button{Text: "检查更新", Variant: ui.ButtonGhost, TestID: "check-update", OnPress: func() { updater.Check(cx) }},
		},
	}
}

// themeRow 是外观选择：跟随系统 / 浅色 / 深色。
func themeRow(cx *core.Scope, current func() string, setTheme func(string)) core.Node {
	colors := ui.ColorsOf(cx)
	choices := []struct{ value, label, testID string }{
		{themeSystem, "跟随系统", "theme-system"},
		{themeLight, "浅色", "theme-light"},
		{themeDark, "深色", "theme-dark"},
	}
	buttons := make([]core.Node, 0, len(choices))
	for _, c := range choices {
		choice := c
		active := func() bool { return normalizeTheme(current()) == choice.value }
		buttons = append(buttons, base.Button{
			TestID:   choice.testID,
			Selected: active,
			OnPress:  func(core.PressEvent) { setTheme(choice.value) },
			StyleFunc: func() core.Style {
				s := core.Style{CornerRadius: 8, Padding: core.Symmetric(5, 10), AlignItems: core.AlignCenter}
				if active() {
					s.Background = colors.Accent()
				} else {
					s.Background = colors.Line()
				}
				return s
			},
			Children: []core.Node{core.Text{
				Content: choice.label,
				Style:   core.Style{FontSize: 13, FontWeight: core.FontWeightSemibold},
				StyleFunc: func() core.Style {
					if active() {
						return core.Style{Color: colors.OnAccent()}
					}
					return core.Style{Color: colors.Text()}
				},
			}},
		})
	}
	return core.View{
		Style: core.Style{
			Direction: core.Row, Gap: 8, AlignItems: core.AlignCenter,
			CornerRadius: 12, BorderWidth: 1, Padding: core.Symmetric(12, 16),
		},
		StyleFunc: func() core.Style {
			return core.Style{Background: colors.Surface(), BorderColor: colors.Line()}
		},
		Children: []core.Node{
			core.Text{Content: "外观", Style: core.Style{FontSize: 15}, StyleFunc: ui.Colored(colors.Text)},
			spacer(),
			core.View{Style: core.Style{Direction: core.Row, Gap: 6}, Children: buttons},
		},
	}
}

// inputRow 是一行"标签 + 数字输入框"。
func inputRow(cx *core.Scope, label, testID string, value *core.Signal[string]) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		Style: core.Style{
			Direction: core.Row, Gap: 12, AlignItems: core.AlignCenter,
			CornerRadius: 12, BorderWidth: 1, Padding: core.Symmetric(12, 16),
		},
		StyleFunc: func() core.Style {
			return core.Style{Background: colors.Surface(), BorderColor: colors.Line()}
		},
		Children: []core.Node{
			core.Text{Content: label, Style: core.Style{FontSize: 15}, StyleFunc: ui.Colored(colors.Text)},
			spacer(),
			ui.Input{
				Value:    func() string { return value.Get() },
				OnChange: func(s string) { value.Set(s) },
				TestID:   testID,
				Style:    core.Style{Width: core.Pt(90), FontSize: 15},
			},
		}}
}

// pageFrame 是除复习页外各页的统一外壳：标题 + 内容区。
// booksPage 列出所有词书：显示词数、已背次数、已学进度，
// 并可"开始/再背一次/刷新次数"。
func booksPage(cx *core.Scope, store *core.Persisted[AppData], selectBook, reciteAgain, resetCount func(string)) core.Node {
	row := func(_ *core.Scope, item func() domain.Deck, _ func() int) core.Node {
		d := item()
		return bookCard(cx, store, d, selectBook, reciteAgain, resetCount)
	}
	return pageFrame(cx, "选择词书", func() []core.Node {
		return []core.Node{
			core.Scroll{HideIndicator: true, Style: core.Style{FlexGrow: 1}, Children: []core.Node{
				core.View{Style: core.Style{Gap: 10}, Children: []core.Node{
					core.Each(
						func() []domain.Deck { return store.Get().Decks },
						func(d domain.Deck) string { return d.ID },
						row,
					),
				}},
			}},
		}
	})
}

// bookCard 是一本词书：标题 + 词数、已背次数、已学进度，以及三个操作按钮。
func bookCard(cx *core.Scope, store *core.Persisted[AppData], d domain.Deck, selectBook, reciteAgain, resetCount func(string)) core.Node {
	colors := ui.ColorsOf(cx)
	deckID := d.ID

	total := func() int {
		n := 0
		for _, c := range store.Get().Cards {
			if c.DeckID == deckID {
				n++
			}
		}
		return n
	}
	learned := func() int {
		dd := store.Get()
		n := 0
		for _, c := range dd.Cards {
			if c.DeckID != deckID {
				continue
			}
			if st, ok := dd.States[c.ID]; ok && !st.IsNew() {
				n++
			}
		}
		return n
	}
	recite := func() int { return store.Get().ReciteCounts[deckID] }
	active := func() bool { return store.Get().ActiveDeck == deckID }

	return core.View{
		Style: core.Style{
			CornerRadius: 12, BorderWidth: 1, Padding: core.All(14), Gap: 10,
		},
		StyleFunc: func() core.Style {
			return core.Style{Background: colors.Surface(), BorderColor: colors.Line()}
		},
		Children: []core.Node{
			core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8}, Children: []core.Node{
				core.Text{Content: d.Name, Style: core.Style{FontSize: 16, FontWeight: core.FontWeightSemibold}, StyleFunc: ui.Colored(colors.Text), TestID: "book-" + deckID + "-name"},
				core.Show{When: active, Then: func(*core.Scope) core.Node {
					return core.Text{Content: "✓ 当前", Style: core.Style{FontSize: 12}, StyleFunc: ui.Colored(colors.Accent)}
				}},
				spacer(),
				core.Text{ContentFunc: func() string { return fmt.Sprintf("共 %d 词", total()) }, Style: core.Style{FontSize: 12}, StyleFunc: ui.Colored(colors.Muted)},
			}},
			core.Text{ContentFunc: func() string {
				return fmt.Sprintf("已背 %d 次 · 已学 %d/%d", recite(), learned(), total())
			}, Style: core.Style{FontSize: 12}, StyleFunc: ui.Colored(colors.Muted), TestID: "book-" + deckID + "-count"},
			core.Text{ContentFunc: func() string {
				return roundAccuracyText(store.Get().RoundStats[deckID])
			}, Style: core.Style{FontSize: 12}, StyleFunc: ui.Colored(colors.Muted), TestID: "book-" + deckID + "-accuracy"},
			core.Show{When: func() bool { return len(deckTags(store.Get(), deckID)) > 0 }, Then: func(*core.Scope) core.Node {
				return core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6, AlignItems: core.AlignCenter}, Children: []core.Node{
					core.Text{Content: "覆盖：", Style: core.Style{FontSize: 12}, StyleFunc: ui.Colored(colors.Muted)},
					core.Each(
						func() []string { return deckTags(store.Get(), deckID) },
						func(t string) string { return t },
						func(_ *core.Scope, item func() string, _ func() int) core.Node {
							return tagChip(cx, item)
						},
					),
				}}
			}},
			core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{
				miniButton(cx, "开始背", "book-"+deckID+"-select", true, func() { selectBook(deckID) }),
				miniButton(cx, "再背一次", "book-"+deckID+"-again", false, func() { reciteAgain(deckID) }),
				miniButton(cx, "刷新次数", "book-"+deckID+"-reset", false, func() { resetCount(deckID) }),
			}},
		}}
}

// deckTags 统计一个卡组里出现过的考试标注（四级 / 六级 / 考研），按固定顺序返回。
func deckTags(d AppData, deckID string) []string {
	order := []string{"四级", "六级", "考研"}
	seen := map[string]bool{}
	for _, c := range d.Cards {
		if c.DeckID != deckID {
			continue
		}
		for _, t := range tagsOf(c) {
			seen[t] = true
		}
	}
	out := make([]string, 0, len(order))
	for _, t := range order {
		if seen[t] {
			out = append(out, t)
		}
	}
	return out
}

// tagChip 是一个小的考试标注标签。
func tagChip(cx *core.Scope, text func() string) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		Style: core.Style{CornerRadius: 6, Padding: core.Symmetric(2, 7)},
		StyleFunc: func() core.Style {
			return core.Style{Background: ui.Alpha(colors.Accent(), 0.14)}
		},
		Children: []core.Node{core.Text{
			ContentFunc: text, Style: core.Style{FontSize: 11},
			StyleFunc: ui.Colored(colors.Accent),
		}},
	}
}

// roundAccuracyText 把每本词书各轮的答题统计格式化成一行正确率说明。
func roundAccuracyText(statsByRound []domain.RoundStat) string {
	parts := make([]string, 0, len(statsByRound))
	for i, r := range statsByRound {
		if r.Total <= 0 {
			continue
		}
		parts = append(parts, fmt.Sprintf("第%d轮 %d%%（%d/%d）",
			i+1, stats.Accuracy(r.Correct, r.Total), r.Correct, r.Total))
	}
	if len(parts) == 0 {
		return "正确率：暂无记录"
	}
	return "正确率：" + strings.Join(parts, " · ")
}

// miniButton 是词书卡里的紧凑操作按钮。primary 为主色填充。
func miniButton(cx *core.Scope, label, testID string, primary bool, onPress func()) core.Node {
	colors := ui.ColorsOf(cx)
	return base.Button{
		TestID:  testID,
		OnPress: func(core.PressEvent) { onPress() },
		StyleFunc: func() core.Style {
			s := core.Style{CornerRadius: 8, Padding: core.Symmetric(7, 12), FlexGrow: 1, AlignItems: core.AlignCenter}
			if primary {
				s.Background = colors.Accent()
			} else {
				s.BorderWidth = 1
				s.BorderColor = colors.Line()
			}
			return s
		},
		Children: []core.Node{core.Text{
			Content: label, Style: core.Style{FontSize: 13, FontWeight: core.FontWeightSemibold},
			StyleFunc: func() core.Style {
				if primary {
					return core.Style{Color: colors.OnAccent()}
				}
				return core.Style{Color: colors.Text()}
			},
		}},
	}
}

// pageFrame 是除复习页外各页的统一外壳：标题 + 内容区。
func pageFrame(cx *core.Scope, title string, content func() []core.Node) core.Node {
	colors := ui.ColorsOf(cx)
	children := append([]core.Node{
		core.Text{Content: title, Style: core.Style{FontSize: 18, FontWeight: core.FontWeightBold}, StyleFunc: ui.Colored(colors.Text)},
	}, content()...)
	return core.View{Style: core.Style{FlexGrow: 1, Gap: 12, Direction: core.Column}, Children: children}
}

// toggleRow 是一行开关：标签 + 右侧开/关按钮。
func toggleRow(cx *core.Scope, label, testID string, on func() bool, toggle func()) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		Style: core.Style{
			Direction: core.Row, Gap: 12, AlignItems: core.AlignCenter,
			CornerRadius: 12, BorderWidth: 1, Padding: core.Symmetric(12, 16),
		},
		StyleFunc: func() core.Style {
			return core.Style{Background: colors.Surface(), BorderColor: colors.Line()}
		},
		Children: []core.Node{
			core.Text{Content: label, Style: core.Style{FontSize: 15}, StyleFunc: ui.Colored(colors.Text)},
			spacer(),
			base.Button{
				TestID:   testID,
				Selected: on,
				OnPress:  func(core.PressEvent) { toggle() },
				StyleFunc: func() core.Style {
					s := core.Style{CornerRadius: 20, Padding: core.Symmetric(5, 14)}
					if on() {
						s.Background = colors.Accent()
					} else {
						s.Background = colors.Line()
					}
					return s
				},
				Children: []core.Node{core.Text{
					ContentFunc: func() string {
						if on() {
							return "开"
						}
						return "关"
					},
					TestID: testID + "-value",
					Style:  core.Style{FontSize: 13, FontWeight: core.FontWeightSemibold},
					StyleFunc: func() core.Style {
						if on() {
							return core.Style{Color: colors.OnAccent()}
						}
						return core.Style{Color: colors.Muted()}
					},
				}},
			},
		}}
}

func doneView(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		Style: core.Style{
			FlexGrow: 1, Gap: 10, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
			CornerRadius: 16, BorderWidth: 1, Padding: core.All(24),
		},
		StyleFunc: func() core.Style {
			return core.Style{Background: colors.Surface(), BorderColor: colors.Line()}
		},
		Children: []core.Node{
			core.Text{Content: "🎉 今日完成", Style: core.Style{FontSize: 24, FontWeight: core.FontWeightBold}, StyleFunc: ui.Colored(colors.Text), TestID: "done"},
			core.Text{Content: "今天的学习计划完成了，明天再来。", Style: core.Style{FontSize: 14}, StyleFunc: ui.Colored(colors.Muted)},
		}}
}

func chip(cx *core.Scope, testID string, text func() string) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		Style: core.Style{
			CornerRadius: 10, BorderWidth: 1, Padding: core.Symmetric(4, 10),
		},
		StyleFunc: func() core.Style {
			return core.Style{Background: colors.Surface(), BorderColor: colors.Line()}
		},
		Children: []core.Node{core.Text{ContentFunc: text, Style: core.Style{FontSize: 12}, StyleFunc: ui.Colored(colors.Muted), TestID: testID}},
	}
}

func spacer() core.Node { return core.View{Style: core.Style{FlexGrow: 1}} }

func optionLabel(_ int, text string) string { return text }

func answerText(v cardView) string {
	if v.answer >= 0 && v.answer < len(v.options) {
		return v.options[v.answer]
	}
	return ""
}

// isStopword 报告是否是不适合作为词卡考点的常见虚词。
func isStopword(w string) bool {
	switch strings.ToLower(strings.TrimSpace(w)) {
	case "a", "an", "the", "of", "to", "in", "on", "at", "by", "for",
		"is", "am", "are", "was", "were", "be", "and", "or", "but", "if":
		return true
	}
	return false
}

// ipaOf 取卡片自带的音标，没有时查内置音标索引。
func ipaOf(c domain.Card) string {
	if c.Extra != nil {
		if s, ok := c.Extra["ipa"].(string); ok && s != "" {
			return s
		}
	}
	return dictionary.IPA(c.Front)
}

// wordDetail 汇总单词的详细词条：多例句、近反义词、发音相近词、词形变化。
func wordDetail(word string) string {
	return detailText(dictionary.ExamplesOf(word), dictionary.ThesaurusOf(word),
		dictionary.SimilarOf(word), dictionary.FormsOf(word))
}

// detailText 把词条各部分拼成多行文本；查词页与答题反馈共用同一格式。
// 近反义词、发音相近词与词形变化逐词列出，并在每个词后写出中文释义。
func detailText(exs []dictionary.Example, th dictionary.Thesaurus, sim, forms []string) string {
	var lines []string
	for _, ex := range exs {
		line := "例：" + ex.En
		if ex.Zh != "" {
			line += " — " + ex.Zh
		}
		lines = append(lines, line)
	}
	lines = append(lines, relatedLines("词形变化", forms)...)
	lines = append(lines, relatedLines("近义词", th.Synonyms)...)
	lines = append(lines, relatedLines("反义词", th.Antonyms)...)
	lines = append(lines, relatedLines("发音相近", sim)...)
	return strings.Join(lines, "\n")
}

// relatedLines 把一个词组的每个相关词连同中文释义渲染成多行。
func relatedLines(label string, words []string) []string {
	var lines []string
	for _, w := range words {
		m := shortMeaning(dictionary.RelatedMeaning(w))
		if m == "" {
			continue
		}
		if len(lines) == 0 {
			lines = append(lines, label+"：")
		}
		lines = append(lines, w+"："+m)
	}
	return lines
}

// shortMeaning 把过长的释义截到一句，避免相关词列表把卡片撑得很长；
// 只有确实很长的释义才截断，常见词的多个词性都保留。
func shortMeaning(m string) string {
	const limit = 80
	r := []rune(m)
	if len(r) <= limit {
		return m
	}
	return string(r[:limit]) + "…"
}

func deckName(d AppData, id string) string {
	if id == "" {
		return "全部卡组"
	}
	for _, deck := range d.Decks {
		if deck.ID == id {
			return deck.Name
		}
	}
	return "全部卡组"
}

func colorsSurface(cx *core.Scope) core.Color { return ui.ColorsOf(cx).Surface() }
func colorsLine(cx *core.Scope) core.Color    { return ui.ColorsOf(cx).Line() }

func clampInt(x, lo, hi int) int {
	if x < lo {
		return lo
	}
	if x > hi {
		return hi
	}
	return x
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// seedData 首次启动：内置词书即卡组，默认选中第一本。
func seedData() AppData {
	decks, cards := builtinData()
	active := "cet4"
	if len(decks) > 0 {
		active = decks[0].ID
	}
	return AppData{
		Decks:      append([]domain.Deck(nil), decks...),
		Cards:      cards,
		States:     map[string]domain.ReviewState{},
		Settings:   domain.DefaultSettings(),
		ActiveDeck: active,
		AutoSpeak:  true,
	}
}

func main() { nsgo.Run(Root) }
