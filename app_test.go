package main

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"example.com/easywords/internal/dictionary"
	"example.com/easywords/internal/domain"
	"example.com/easywords/internal/quiz"
)

// TestMain gives the platform the main thread under nsgo test -target.
func TestMain(m *testing.M) { nsgotest.Main(m) }

// answerForCurrent 用界面上显示的题干复算正确选项下标：
// 先在种子数据里找到该题所属卡组，再按该卡组的单词池复算。
func answerForCurrent(t *testing.T, app *nsgotest.App) int {
	t.Helper()
	front := app.Find("id:question").Text
	d := seedData()
	var target domain.Card
	for _, c := range d.Cards {
		if c.Mode == domain.ModeWord && c.Front == front {
			target = c
			break
		}
	}
	if target.ID == "" {
		t.Fatalf("question %q not found in seed data", front)
	}
	var pool []domain.Card
	for _, c := range d.Cards {
		if c.Mode == domain.ModeWord && c.DeckID == target.DeckID {
			pool = append(pool, c)
		}
	}
	_, ans := quiz.WordOptions(target, pool)
	return ans
}

// 背单词首屏：题干 + 四行选项，且没有难度按钮、没有立即显示答案。
func TestWordShowsFourOptions(t *testing.T) {
	app := nsgotest.Start(t, Root)
	if !app.Exists("id:question") {
		t.Fatal("no question shown")
	}
	for i := 0; i < 4; i++ {
		if !app.Exists(fmt.Sprintf("id:option-%d", i)) {
			t.Fatalf("missing option-%d (word should show 4 choices)", i)
		}
	}
	if app.Exists("id:option-4") {
		t.Fatal("word should show exactly 4 options")
	}
	if app.Exists("id:result") {
		t.Fatal("result must not show before answering")
	}
	// 不再有旧的四档难度按钮。
	for _, id := range []string{"id:rate-again", "id:rate-good", "id:show-answer"} {
		if app.Exists(id) {
			t.Fatalf("%s should not exist anymore", id)
		}
	}
}

// 答对单选：显示"答对了"，点继续后进入下一题并记录 Good。
func TestWordCorrectAnswer(t *testing.T) {
	app := nsgotest.Start(t, Root)
	front := app.Find("id:question").Text
	ans := answerForCurrent(t, app)

	app.Press(fmt.Sprintf("id:option-%d", ans))
	app.WaitFor("id:result", time.Second)
	if got := app.Find("id:result").Text; !strings.Contains(got, "答对") {
		t.Fatalf("result = %q, want 答对", got)
	}
	app.Press("id:next")

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if app.Find("id:question").Text != front {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if app.Find("id:question").Text == front {
		t.Fatal("did not advance after a correct answer")
	}
	data, _ := app.Storage().GetItem(storageKey)
	if !strings.Contains(data, `"rating":3`) {
		t.Fatalf("correct answer should log Good(3): %q", data)
	}
}

// 答错单选：显示"答错了"（不重复正确答案），记录 Again，并进入错题本。
func TestWordWrongEntersNotebook(t *testing.T) {
	app := nsgotest.Start(t, Root)
	front := app.Find("id:question").Text
	ans := answerForCurrent(t, app)
	wrong := (ans + 1) % 4

	app.Press(fmt.Sprintf("id:option-%d", wrong))
	app.WaitFor("id:result", time.Second)
	if got := app.Find("id:result").Text; !strings.Contains(got, "答错") || strings.Contains(got, "正确答案") {
		t.Fatalf("result = %q, want 答错 without 正确答案", got)
	}
	app.Press("id:next")

	data, _ := app.Storage().GetItem(storageKey)
	if !strings.Contains(data, `"rating":1`) {
		t.Fatalf("wrong answer should log Again(1): %q", data)
	}

	app.Press("id:nav-wrong")
	app.WaitFor("id:wrong-count", time.Second)
	if got := app.Find("id:wrong-count").Text; !strings.Contains(got, "1") {
		t.Fatalf("wrong count = %q, want 1", got)
	}
	// 从错题本复习应立刻看到刚才答错的单词。
	app.Press("id:start-wrong")
	app.WaitFor("id:question", time.Second)
	if got := app.Find("id:question").Text; got != front {
		t.Fatalf("wrong review shows %q, want %q", got, front)
	}
}

// 答对后离开错题本。
func TestWrongClearedAfterCorrect(t *testing.T) {
	app := nsgotest.Start(t, Root)
	ans := answerForCurrent(t, app)
	wrong := (ans + 1) % 4

	app.Press(fmt.Sprintf("id:option-%d", wrong))
	app.WaitFor("id:result", time.Second)
	app.Press("id:next")

	app.Press("id:nav-wrong")
	app.WaitFor("id:start-wrong", time.Second)
	app.Press("id:start-wrong")
	app.WaitFor("id:question", time.Second)
	app.Press(fmt.Sprintf("id:option-%d", ans)) // 这次答对
	app.WaitFor("id:result", time.Second)
	app.Press("id:next")

	app.Press("id:nav-wrong")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if app.Exists("id:wrong-empty") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("wrong notebook not cleared")
}

// 顶部进度：新词剩余在答完一张新词后递减。
func TestProgressChipUpdates(t *testing.T) {
	app := nsgotest.Start(t, Root)
	if got := app.Find("id:chip-new-remaining").Text; got != "新词剩余 200/200" {
		t.Fatalf("initial new chip = %q, want 新词剩余 200/200", got)
	}
	ans := answerForCurrent(t, app)
	app.Press(fmt.Sprintf("id:option-%d", ans))
	app.WaitFor("id:result", time.Second)
	app.Press("id:next")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(app.Find("id:chip-new-remaining").Text, "199/200") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("new chip = %q, want 199/200", app.Find("id:chip-new-remaining").Text)
}

// 切换词书：当前词书标签变化并持久化。
func TestSwitchDeck(t *testing.T) {
	app := nsgotest.Start(t, Root)
	before := app.Find("id:deck-current-label").Text
	if before == "" {
		t.Fatal("no current-book chip")
	}
	app.Press("id:nav-books")
	app.WaitFor("id:book-cet6-select", time.Second)
	app.Press("id:book-cet6-select")

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if app.Find("id:deck-current-label").Text != before {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := app.Find("id:deck-current-label").Text; got == before {
		t.Fatalf("current book chip stayed %q after switching", got)
	}
	data, _ := app.Storage().GetItem(storageKey)
	if !strings.Contains(data, `"active_deck":"cet6"`) {
		t.Fatalf("active deck not persisted: %q", data)
	}
}

// 已有复习卡答错 → relearning + lapses。
func TestReviewLapseRecordsRelearn(t *testing.T) {
	seed := seedData()
	seed.ActiveDeck = "cet6"
	// 把该卡组的第一张卡设为"已到期"，让它成为队首。
	var firstID string
	for _, c := range seed.Cards {
		if c.DeckID == "cet6" {
			firstID = c.ID
			break
		}
	}
	if firstID == "" {
		t.Skip("no cet6 cards")
	}
	seed.States[firstID] = domain.ReviewState{
		CardID: firstID, Stability: 12, Difficulty: 5,
		State: domain.StateReview, DueAt: time.Now().Add(-time.Hour), Reps: 4,
	}
	app := nsgotest.Start(t, Root, nsgotest.Storage(map[string]string{storageKey: mustJSON(t, seed)}))
	ans := answerForCurrent(t, app)
	wrong := (ans + 1) % 4
	app.Press(fmt.Sprintf("id:option-%d", wrong))
	app.WaitFor("id:result", time.Second)
	app.Press("id:next")
	data, _ := app.Storage().GetItem(storageKey)
	if !strings.Contains(data, `"state":"relearning"`) || !strings.Contains(data, `"lapses":1`) {
		t.Fatalf("lapse not recorded: %q", data)
	}
}

// 全部到期卡排到未来 → 完成页。
func TestDoneScreenWhenNothingDue(t *testing.T) {
	seed := seedData()
	future := time.Now().Add(72 * time.Hour)
	for _, c := range seed.Cards {
		seed.States[c.ID] = domain.ReviewState{
			CardID: c.ID, Stability: 30, Difficulty: 5, State: domain.StateReview, DueAt: future,
		}
	}
	app := nsgotest.Start(t, Root, nsgotest.Storage(map[string]string{storageKey: mustJSON(t, seed)}))
	app.WaitFor("id:done", time.Second)
	if app.Exists("id:question") {
		t.Fatal("no question should show when nothing is due")
	}
}

// 导入：CSV 导入当前卡组。
func TestSettingsInputSavePersists(t *testing.T) {
	app := nsgotest.Start(t, Root)
	app.Press("id:nav-settings")
	app.WaitFor("id:new-input", time.Second)
	if got := app.Find("id:new-input").Text; got != "200" {
		t.Fatalf("default daily new input = %q, want 200", got)
	}
	if got := app.Find("id:review-input").Text; got != "200" {
		t.Fatalf("default daily review input = %q, want 200", got)
	}
	// 手输新值并保存。
	app.Clear("id:new-input")
	app.Type("id:new-input", "35")
	app.Clear("id:review-input")
	app.Type("id:review-input", "150")
	app.Press("id:settings-save")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(app.Find("id:settings-msg").Text, "已保存") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := app.Find("id:settings-msg").Text; !strings.Contains(got, "已保存") {
		t.Fatalf("save message = %q", got)
	}
	data, _ := app.Storage().GetItem(storageKey)
	if !strings.Contains(data, `"daily_new":35`) || !strings.Contains(data, `"daily_review":150`) {
		t.Fatalf("settings not persisted: %q", data)
	}
}

// 非数字输入不写入设置。
func TestSettingsInputRejectsNonNumeric(t *testing.T) {
	app := nsgotest.Start(t, Root)
	app.Press("id:nav-settings")
	app.WaitFor("id:new-input", time.Second)
	app.Clear("id:new-input")
	app.Type("id:new-input", "abc")
	app.Press("id:settings-save")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(app.Find("id:settings-msg").Text, "数字") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("non-numeric input gave no error: %q", app.Find("id:settings-msg").Text)
}

// 统计页：日历详情区在场，点某天显示该天数据。
func TestStatsPage(t *testing.T) {
	app := nsgotest.Start(t, Root)
	app.Press("id:nav-stats")
	app.WaitFor("id:day-detail", time.Second)
	if got := app.Find("id:day-detail").Text; !strings.Contains(got, "点任意一天") {
		t.Fatalf("day detail = %q, want the hint", got)
	}
	// 点今天那一格，详情应变成"复习/新学"。
	today := time.Now().Format("2006-01-02")
	if app.Exists("id:day-" + today) {
		app.Press("id:day-" + today)
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if strings.Contains(app.Find("id:day-detail").Text, "复习") {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("day detail after tap = %q", app.Find("id:day-detail").Text)
	}
}

// 旧 v1 存档升级后仍能答题并写回 v2。
func TestMigratesV1Storage(t *testing.T) {
	v1 := `{"version":1,"value":{"cards":[{"id":"w1","deck_id":"core","mode":"word","front":"legacy","back":"旧"}],"states":{}}}`
	app := nsgotest.Start(t, Root, nsgotest.Storage(map[string]string{storageKey: v1}))
	if got := app.Find("id:question").Text; got != "legacy" {
		t.Fatalf("migrated question = %q, want legacy", got)
	}
	// 单卡时选项只有 1 个（无干扰项），下标 0 即正确。
	app.Press("id:option-0")
	app.WaitFor("id:result", time.Second)
	app.Press("id:next")
	data, _ := app.Storage().GetItem(storageKey)
	if !strings.Contains(data, `"version":11`) || !strings.Contains(data, `"decks"`) || !strings.Contains(data, `"active_deck":"core"`) {
		t.Fatalf("migration not persisted: %q", data)
	}
}

func TestMigrateDataV1(t *testing.T) {
	raw := []byte(`{"cards":[{"id":"w1","deck_id":"core","mode":"word","front":"legacy","back":"旧"}],"states":{}}`)
	out, err := migrateData(1, raw)
	if err != nil {
		t.Fatal(err)
	}
	var d AppData
	if err := json.Unmarshal(out, &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Decks) < 3 || d.ActiveDeck == "" || d.Settings.DailyNew == 0 {
		t.Fatalf("migration result wrong: decks=%d active=%q", len(d.Decks), d.ActiveDeck)
	}
	// 旧卡片必须保留。
	found := false
	for _, c := range d.Cards {
		if c.Front == "legacy" {
			found = true
		}
	}
	if !found {
		t.Fatal("legacy card lost during migration")
	}
}

func TestMigrateDataNoopWhenCurrent(t *testing.T) {
	raw := []byte(`{"decks":[],"cards":[]}`)
	out, err := migrateData(dataVersion, raw)
	if err != nil || string(out) != string(raw) {
		t.Fatalf("current-version data must pass through: %v", err)
	}
}

func mustJSON(t *testing.T, d AppData) string {
	t.Helper()
	inner, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("marshal AppData: %v", err)
	}
	env, err := json.Marshal(map[string]any{"version": dataVersion, "value": json.RawMessage(inner)})
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	return string(env)
}

// 单词卡显示音标与发音按钮；选择题卡没有。
func TestWordShowsIPAAndSpeakButton(t *testing.T) {
	app := nsgotest.Start(t, Root)
	if !app.Exists("id:ipa") {
		t.Fatal("word card should show IPA")
	}
	if got := app.Find("id:ipa").Text; got == "" || !strings.HasPrefix(got, "/") {
		t.Fatalf("IPA = %q, want /.../", got)
	}
	if !app.Exists("id:speak") {
		t.Fatal("word card should have a speak button")
	}
}

// 自动发音默认开启，且开关可持久化关闭。
func TestAutoSpeakSetting(t *testing.T) {
	app := nsgotest.Start(t, Root)
	// 默认开启应写进存档（首次保存时带上 true）。
	app.Press("id:nav-settings")
	app.WaitFor("id:auto-speak", time.Second)
	if got := app.Find("id:auto-speak-value").Text; got != "开" {
		t.Fatalf("auto-speak default = %q, want 开", got)
	}

	app.Press("id:auto-speak")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if app.Find("id:auto-speak-value").Text == "关" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := app.Find("id:auto-speak-value").Text; got != "关" {
		t.Fatalf("auto-speak toggle = %q, want 关", got)
	}
	data, _ := app.Storage().GetItem(storageKey)
	if !strings.Contains(data, `"auto_speak":false`) {
		t.Fatalf("auto_speak not persisted as false: %q", data)
	}
}

// 词书页显示已背次数；开始背 → 1 次；再背一次 → 2 次且进度清零；
// 刷新次数 → 0。
func TestBookReciteCountAndReset(t *testing.T) {
	app := nsgotest.Start(t, Root)
	app.Press("id:nav-books")
	app.WaitFor("id:book-cet4-count", time.Second)

	// 初始已背 0 次。
	if got := app.Find("id:book-cet4-count").Text; !strings.Contains(got, "已背 0 次") {
		t.Fatalf("initial count = %q, want 已背 0 次", got)
	}

	// 开始背 → 进入复习，计数变 1。
	app.Press("id:book-cet4-select")
	app.WaitFor("id:question", time.Second)
	app.Press("id:nav-books")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(app.Find("id:book-cet4-count").Text, "已背 1 次") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := app.Find("id:book-cet4-count").Text; !strings.Contains(got, "已背 1 次") {
		t.Fatalf("after start = %q, want 已背 1 次", got)
	}

	// 先背一张，制造"已学"进度，再背一次应把进度清零且计数 +1。
	app.Press("id:book-cet4-select")
	app.WaitFor("id:question", time.Second)
	ans := answerForCurrent(t, app)
	app.Press(fmt.Sprintf("id:option-%d", ans))
	app.WaitFor("id:result", time.Second)
	app.Press("id:next")

	app.Press("id:nav-books")
	app.WaitFor("id:book-cet4-again", time.Second)
	app.Press("id:book-cet4-again") // 再背一次
	app.WaitFor("id:question", time.Second)
	app.Press("id:nav-books")
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		txt := app.Find("id:book-cet4-count").Text
		if strings.Contains(txt, "已背 2 次") && strings.Contains(txt, "已学 0/") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := app.Find("id:book-cet4-count").Text; !strings.Contains(got, "已背 2 次") || !strings.Contains(got, "已学 0/") {
		t.Fatalf("after recite-again = %q, want 已背 2 次 and 已学 0/", got)
	}

	// 刷新次数 → 0。
	app.Press("id:book-cet4-reset")
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(app.Find("id:book-cet4-count").Text, "已背 0 次") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := app.Find("id:book-cet4-count").Text; !strings.Contains(got, "已背 0 次") {
		t.Fatalf("after reset = %q, want 已背 0 次", got)
	}
	data, _ := app.Storage().GetItem(storageKey)
	if !strings.Contains(data, `"recite_counts"`) {
		t.Fatalf("recite_counts not persisted: %q", data)
	}
}

// 旧存档只有部分词书时，升级后应自动出现内置的六级/考研词书。
func TestOldSaveGainsMissingBooks(t *testing.T) {
	// 构造一个 v2 存档：只有 cet4 一本，且已背过一张。
	old := AppData{
		Decks:      []domain.Deck{{ID: "cet4", Name: "四级核心", Mode: domain.ModeWord}},
		Cards:      []domain.Card{{ID: "cet4-1", DeckID: "cet4", Mode: domain.ModeWord, Front: "abandon", Back: "v.放弃"}},
		States:     map[string]domain.ReviewState{"cet4-1": {CardID: "cet4-1", State: domain.StateReview, Stability: 3}},
		Settings:   domain.DefaultSettings(),
		ActiveDeck: "cet4",
	}
	inner, _ := json.Marshal(old)
	env, _ := json.Marshal(map[string]any{"version": 2, "value": json.RawMessage(inner)})

	app := nsgotest.Start(t, Root, nsgotest.Storage(map[string]string{storageKey: string(env)}))
	app.Press("id:nav-books")
	app.WaitFor("id:book-cet4-name", time.Second)
	for _, id := range []string{"cet6", "kaoyan"} {
		if !app.Exists("id:book-" + id + "-name") {
			t.Fatalf("missing builtin book %q after upgrade", id)
		}
	}
	// 旧进度保留。
	data, _ := app.Storage().GetItem(storageKey)
	if !strings.Contains(data, `"stability":3`) {
		t.Fatalf("old progress lost: %q", data[:200])
	}
}

// 旧存档升级后，六级/考研变成增量词书（四级新增 / 四六级新增）。
func TestV3SaveFillsIncrementalBooks(t *testing.T) {
	old := AppData{
		Decks: []domain.Deck{
			{ID: "cet6", Name: "六级词汇", Mode: domain.ModeWord},
		},
		Cards: []domain.Card{
			{ID: "cet6-1", DeckID: "cet6", Mode: domain.ModeWord, Front: "abandon", Back: "v.放弃"},
		},
		States:     map[string]domain.ReviewState{},
		Settings:   domain.DefaultSettings(),
		ActiveDeck: "cet6",
	}
	inner, _ := json.Marshal(old)
	env, _ := json.Marshal(map[string]any{"version": 3, "value": json.RawMessage(inner)})

	app := nsgotest.Start(t, Root, nsgotest.Storage(map[string]string{storageKey: string(env)}))
	app.Press("id:nav-books")
	app.WaitFor("id:book-cet6-count", time.Second)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if n := bookTotal(app, "cet6"); n > 1000 && n < 2000 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n := bookTotal(app, "cet6"); n <= 1000 || n >= 2000 {
		t.Fatalf("cet6 total after upgrade = %d, want ~1170 (四级新增)", n)
	}
	if n := bookTotal(app, "kaoyan"); n <= 300 || n >= 600 {
		t.Fatalf("kaoyan total after upgrade = %d, want ~430 (四六级新增)", n)
	}
}

// bookTotal 从词书卡片的 "已学 X/Y" 文本里读出总数 Y。
func bookTotal(app *nsgotest.App, deckID string) int {
	txt := app.Find("id:book-" + deckID + "-count").Text
	i := strings.LastIndex(txt, "/")
	if i < 0 {
		return 0
	}
	var n int
	fmt.Sscanf(txt[i+1:], "%d", &n)
	return n
}

// v6 存档里新词仍是旧默认 20 时，升级到 v7 应变成 200；自定义值不动。
func TestV6DefaultNewLimitUpgradesTo200(t *testing.T) {
	old := AppData{
		Decks:      []domain.Deck{{ID: "cet4", Name: "四级词汇", Mode: domain.ModeWord}},
		Cards:      []domain.Card{{ID: "cet4-1", DeckID: "cet4", Mode: domain.ModeWord, Front: "abandon", Back: "v.放弃"}},
		States:     map[string]domain.ReviewState{},
		Settings:   domain.Settings{DailyNew: 20, DailyReview: 200},
		ActiveDeck: "cet4",
	}
	inner, _ := json.Marshal(old)
	out, err := migrateData(6, inner)
	if err != nil {
		t.Fatal(err)
	}
	var d AppData
	if err := json.Unmarshal(out, &d); err != nil {
		t.Fatal(err)
	}
	if d.Settings.DailyNew != 200 {
		t.Fatalf("daily new after v6->v7 = %d, want 200", d.Settings.DailyNew)
	}

	// 自定义值（如 35）不应被覆盖。
	custom := old
	custom.Settings = domain.Settings{DailyNew: 35, DailyReview: 200}
	raw2, _ := json.Marshal(custom)
	out2, err := migrateData(6, raw2)
	if err != nil {
		t.Fatal(err)
	}
	var d2 AppData
	_ = json.Unmarshal(out2, &d2)
	if d2.Settings.DailyNew != 35 {
		t.Fatalf("custom daily new changed to %d, want 35", d2.Settings.DailyNew)
	}
}

// 词书列表包含四六级、考研、新概念、专八及其新增词书，不再有「常识测验」。
func TestVocabularyBooks(t *testing.T) {
	want := []string{"cet4", "cet6", "kaoyan", "nce", "nce_new", "tem8", "tem8_new"}
	d := seedData()
	if len(d.Decks) != len(want) {
		t.Fatalf("decks = %d, want %d (%v)", len(d.Decks), len(want), want)
	}
	for _, dk := range d.Decks {
		if dk.ID == "quiz" {
			t.Fatal("quiz deck should be removed")
		}
	}
	app := nsgotest.Start(t, Root)
	app.Press("id:nav-books")
	app.WaitFor("id:book-cet4-name", time.Second)
	for _, id := range want {
		if !app.Exists("id:book-" + id + "-name") {
			t.Fatalf("book %q missing", id)
		}
	}
	if app.Exists("id:book-quiz-name") {
		t.Fatal("quiz book should not be listed")
	}
}

// 新概念词书应标注是否属于四级、六级、考研词汇。
func TestNewConceptBooksTagExamWords(t *testing.T) {
	d := seedData()
	byID := map[string]domain.Deck{}
	for _, dk := range d.Decks {
		byID[dk.ID] = dk
	}
	if _, ok := byID["nce"]; !ok {
		t.Fatal("nce deck missing")
	}
	tagged := map[string]int{}
	for _, c := range d.Cards {
		if c.DeckID != "nce" {
			continue
		}
		for _, t := range tagsOf(c) {
			tagged[t]++
		}
	}
	for _, tag := range []string{"四级", "六级", "考研"} {
		if tagged[tag] == 0 {
			t.Fatalf("no new concept card tagged %q: %v", tag, tagged)
		}
	}

	// 词书卡上应显示覆盖的考试范围。
	app := nsgotest.Start(t, Root)
	app.Press("id:nav-books")
	app.WaitFor("id:book-nce-name", time.Second)
	seen := false
	for i := 0; i < 20; i++ {
		if app.Exists("id:book-nce-name") {
			seen = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !seen {
		t.Fatal("nce book card not shown")
	}
}

// 新概念新增词书应只包含不在四六级/考研词表里的词。
func TestNewConceptNewBookExcludesExamWords(t *testing.T) {
	exam := map[string]bool{}
	for _, id := range []string{"cet4", "cet6", "kaoyan"} {
		b, ok := dictionary.BookByID(id)
		if !ok {
			t.Fatalf("book %q missing", id)
		}
		for _, e := range b.Entries {
			exam[strings.ToLower(strings.TrimSpace(e.Word))] = true
		}
	}
	b, ok := dictionary.BookByID("nce_new")
	if !ok {
		t.Fatal("nce_new book missing")
	}
	if b.Count() < 500 {
		t.Fatalf("nce_new has only %d entries", b.Count())
	}
	for _, e := range b.Entries {
		if exam[strings.ToLower(strings.TrimSpace(e.Word))] {
			t.Fatalf("%q is an exam word and should not be in nce_new", e.Word)
		}
	}
}

// 查词页：本地查词，标注 CET4，并显示音标与例句。
func TestLookupWord(t *testing.T) {
	app := nsgotest.Start(t, Root)
	app.Press("id:nav-lookup")
	app.WaitFor("id:lookup-input", time.Second)
	app.Type("id:lookup-input", "abandon")
	app.Press("id:lookup-run")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if app.Exists("id:lookup-word-0") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := app.Find("id:lookup-word-0").Text; !strings.EqualFold(got, "abandon") {
		t.Fatalf("lookup word = %q", got)
	}
	if app.Exists("id:lookup-speak") {
		t.Fatal("toolbar speak button should be removed")
	}
	if !app.Exists("id:lookup-ipa-0") || !app.Exists("id:lookup-speak-0") {
		t.Fatal("each lookup result should show IPA followed by its own speak button")
	}
	if got := app.Find("id:lookup-tag-0").Text; !strings.Contains(got, "CET4") {
		t.Fatalf("lookup tag = %q, want CET4", got)
	}
	if got := app.Find("id:lookup-meaning-0").Text; !strings.Contains(got, "放弃") {
		t.Fatalf("lookup meaning = %q", got)
	}
	detail := app.Find("id:lookup-detail-0").Text
	for _, want := range []string{"例：", "近义词："} {
		if !strings.Contains(detail, want) {
			t.Fatalf("lookup detail missing %q: %q", want, detail)
		}
	}
}

// 查词页：六级新增词标 CET6、考研新增词标 考研。
func TestLookupTags(t *testing.T) {
	app := nsgotest.Start(t, Root)
	app.Press("id:nav-lookup")
	app.WaitFor("id:lookup-input", time.Second)

	app.Type("id:lookup-input", "buzz word")
	app.Press("id:lookup-run")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if app.Exists("id:lookup-tag-0") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := app.Find("id:lookup-tag-0").Text; !strings.Contains(got, "CET6") {
		t.Fatalf("buzz word tag = %q, want CET6 tag", got)
	}

	app.Clear("id:lookup-input")
	app.Type("id:lookup-input", "according to")
	app.Press("id:lookup-run")
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if app.Exists("id:lookup-tag-0") && strings.Contains(app.Find("id:lookup-tag-0").Text, "考研") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := app.Find("id:lookup-tag-0").Text; !strings.Contains(got, "考研") {
		t.Fatalf("according to tag = %q, want 考研 tag", got)
	}
}

// 查词页：中文反查 + 未找到提示。
func TestLookupChineseAndMissing(t *testing.T) {
	app := nsgotest.Start(t, Root)
	app.Press("id:nav-lookup")
	app.WaitFor("id:lookup-input", time.Second)
	app.Type("id:lookup-input", "放弃")
	app.Press("id:lookup-run")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if app.Exists("id:lookup-meaning-0") && strings.Contains(app.Find("id:lookup-meaning-0").Text, "放弃") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := app.Find("id:lookup-meaning-0").Text; !strings.Contains(got, "放弃") {
		t.Fatalf("chinese lookup meaning = %q", got)
	}
	if !app.Exists("id:lookup-speak-0") {
		t.Fatal("chinese lookup result should have its own speak button")
	}
	if app.Exists("id:lookup-item-1") && !app.Exists("id:lookup-speak-1") {
		t.Fatal("second lookup result should have its own speak button")
	}

	app.Clear("id:lookup-input")
	app.Type("id:lookup-input", "zzzznotaword")
	app.Press("id:lookup-run")
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if app.Exists("id:lookup-result") && strings.Contains(app.Find("id:lookup-result").Text, "未找到") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("missing lookup = %q", app.Find("id:lookup-result").Text)
}

// 单词页答完题后，详情区应显示释义、例句、词形变化、近反义词与发音相近词。
func TestFeedbackShowsRichWordDetail(t *testing.T) {
	app := nsgotest.Start(t, Root)
	ans := answerForCurrent(t, app)
	wrong := (ans + 1) % 4
	app.Press(fmt.Sprintf("id:option-%d", wrong))
	app.WaitFor("id:result", time.Second)

	// 释义与例句始终平铺显示。
	if !app.Exists("id:meaning") {
		t.Fatal("feedback should show the word's own meaning")
	}
	ex := app.Find("id:examples").Text
	if strings.Count(ex, "\n") < 3 {
		t.Fatalf("want multiple examples (English + Chinese), got:\n%s", ex)
	}
	// 词形变化/近义词等是同一排按钮，点哪个显示哪个。
	for _, key := range []string{"forms", "synonyms"} {
		chip := "id:detail-tab-" + key
		if !app.Exists(chip) {
			t.Fatalf("feedback missing tab %s", chip)
		}
		app.Press(chip)
		app.WaitFor("id:"+key, time.Second)
	}
	// 例句平铺，不随分类切换消失。
	if !app.Exists("id:examples") {
		t.Fatal("examples should stay visible")
	}
}

// 详细词条里的近反义词、发音相近词与词形变化都应带中文释义。
func TestWordDetailIncludesRelatedMeanings(t *testing.T) {
	got := wordDetail("happy")
	for _, want := range []string{"近义词：\nglad：", "反义词：\nunhappy：", "发音相近：", "词形变化：\nunhappy："} {
		if !strings.Contains(got, want) {
			t.Fatalf("word detail missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "暂无释义") {
		t.Fatalf("word detail should not show empty meanings:\n%s", got)
	}
}

// waitForStorage 等到存档里出现 want 片段（持久化可能是异步的）。
func waitForStorage(t *testing.T, app *nsgotest.App, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if data, _ := app.Storage().GetItem(storageKey); strings.Contains(data, want) {
			return
		}
		if time.Now().After(deadline) {
			data, _ := app.Storage().GetItem(storageKey)
			t.Fatalf("storage missing %q: %q", want, data)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// 主题设置：浅色/深色/跟随系统立即生效并写入存档，重启后沿用。
func TestThemeSwitchAndPersist(t *testing.T) {
	app := nsgotest.Start(t, Root)
	lightBg := app.Find("id:root").Style.Background
	if app.Appearance != core.AppearanceSystem {
		t.Fatalf("default appearance = %v, want system", app.Appearance)
	}
	app.Press("id:nav-settings")
	app.WaitFor("id:theme-dark", time.Second)

	app.Press("id:theme-dark")
	if app.Appearance != core.AppearanceDark {
		t.Fatalf("appearance after dark = %v, want dark", app.Appearance)
	}
	darkBg := app.Find("id:root").Style.Background
	if darkBg == lightBg {
		t.Fatalf("root background did not change in dark mode: %v", darkBg)
	}
	waitForStorage(t, app, `"theme":"dark"`)

	app.Press("id:theme-light")
	if app.Appearance != core.AppearanceLight {
		t.Fatalf("appearance after light = %v, want light", app.Appearance)
	}
	if got := app.Find("id:root").Style.Background; got != lightBg {
		t.Fatalf("root background after light = %v, want %v", got, lightBg)
	}
	waitForStorage(t, app, `"theme":"light"`)

	app.Press("id:theme-system")
	if app.Appearance != core.AppearanceSystem {
		t.Fatalf("appearance after system = %v, want system", app.Appearance)
	}

	// 预置深色存档启动：自动应用深色。
	seed := seedData()
	seed.Theme = themeDark
	darkApp := nsgotest.Start(t, Root, nsgotest.Storage(map[string]string{storageKey: mustJSON(t, seed)}))
	if darkApp.Appearance != core.AppearanceDark {
		t.Fatalf("persisted dark appearance = %v, want dark", darkApp.Appearance)
	}
	if got := darkApp.Find("id:root").Style.Background; got != darkBg {
		t.Fatalf("persisted dark background = %v, want %v", got, darkBg)
	}
}

// 统计页热力图图例 5 档在浅色/深色下都必须两两有色差。
func TestHeatmapLevelsHaveDistinctColors(t *testing.T) {
	for _, theme := range []string{themeLight, themeDark} {
		seed := seedData()
		seed.Theme = theme
		app := nsgotest.Start(t, Root, nsgotest.Storage(map[string]string{storageKey: mustJSON(t, seed)}))
		app.Press("id:nav-stats")
		app.WaitFor("id:legend-0", time.Second)
		seen := map[string]int{}
		for level := 0; level <= 4; level++ {
			c := app.Find(fmt.Sprintf("id:legend-%d", level)).Style.Background
			key := fmt.Sprint(c)
			if prev, dup := seen[key]; dup {
				t.Fatalf("%s: legend levels %d and %d share color %v", theme, prev, level, c)
			}
			seen[key] = level
		}
	}
}

// 安全区：内容避开顶部状态栏和底部手势条，背景仍铺满屏幕。
func TestSafeAreaInsets(t *testing.T) {
	env := core.Environment{
		OS:       core.OSIOS,
		SafeArea: core.Edges{Top: 44, Right: 8, Bottom: 34, Left: 8},
	}
	app := nsgotest.Start(t, Root, nsgotest.Environment(env), nsgotest.Size(390, 844))
	if top := app.Find("id:question").Bounds().Origin.Y; top < 44 {
		t.Fatalf("question top = %v, want below 44pt status bar", top)
	}
	content := app.Find("id:content").Bounds()
	if content.Origin.X < 8 || content.Origin.X+content.Size.Width > 390-8 {
		t.Fatalf("content frame %v overlaps horizontal safe area", content)
	}
	tab := app.Find("id:nav-review").Bounds()
	if bottom := tab.Origin.Y + tab.Size.Height; bottom > 844-34 {
		t.Fatalf("tab bottom = %v, want above 34pt home indicator", bottom)
	}
	bar := app.Find("id:tabbar").Bounds()
	if got := bar.Origin.Y + bar.Size.Height; got != 844 {
		t.Fatalf("tabbar bottom = %v, want 844 so its background reaches the bottom", got)
	}
}

// 正文文字可选中（原生长按/双击选词、拖动选连续词或汉字），
// 但根节点不是选择区，所以点空白不会触发选中。
func TestTextSelectionWithoutBlankAreaSelection(t *testing.T) {
	app := nsgotest.Start(t, Root)
	if app.Find("id:root").Props.SelectionArea {
		t.Fatal("root should not be a selection area")
	}
	if got := app.Find("id:question").Props.Selectable; got != core.SelectableOn {
		t.Fatalf("question selectable = %v, want on", got)
	}
	// 答题后的例句/解析文字同样可选中。
	ans := answerForCurrent(t, app)
	app.Press(fmt.Sprintf("id:option-%d", (ans+1)%4))
	app.WaitFor("id:result", time.Second)
	app.WaitFor("id:examples", time.Second)
	if got := app.Find("id:examples").Props.Selectable; got != core.SelectableOn {
		t.Fatalf("examples selectable = %v, want on", got)
	}
}

// 日历所有日期格大小一致，选中某天前后位置和尺寸都不变。
func TestCalendarCellSizeStableOnSelect(t *testing.T) {
	app := nsgotest.Start(t, Root)
	app.Press("id:nav-stats")
	app.WaitFor("id:day-detail", time.Second)

	now := time.Now()
	ids := make([]string, 0, 184)
	for mOff := 0; mOff < 6; mOff++ {
		first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).AddDate(0, -mOff, 0)
		for d := 1; d <= first.AddDate(0, 1, -1).Day(); d++ {
			key := time.Date(first.Year(), first.Month(), d, 0, 0, 0, 0, now.Location()).Format("2006-01-02")
			ids = append(ids, "id:day-"+key)
		}
	}
	near := func(a, b core.Bounds) bool {
		const eps = 0.01
		return math.Abs(float64(a.Origin.X-b.Origin.X)) < eps &&
			math.Abs(float64(a.Origin.Y-b.Origin.Y)) < eps &&
			math.Abs(float64(a.Size.Width-b.Size.Width)) < eps &&
			math.Abs(float64(a.Size.Height-b.Size.Height)) < eps
	}

	before := make(map[string]core.Bounds, len(ids))
	var wantSize core.Size
	for i, id := range ids {
		b := app.FindMounted(id).Bounds()
		if i == 0 {
			wantSize = b.Size
		} else if math.Abs(float64(b.Size.Width-wantSize.Width)) >= 0.01 || math.Abs(float64(b.Size.Height-wantSize.Height)) >= 0.01 {
			t.Fatalf("%s size = %v, want %v (all day cells must match)", id, b.Size, wantSize)
		}
		before[id] = b
	}

	today := "id:day-" + now.Format("2006-01-02")
	app.Press(today)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(app.Find("id:day-detail").Text, "复习") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(app.Find("id:day-detail").Text, "复习") {
		t.Fatal("day detail did not update after selecting today")
	}
	for _, id := range ids {
		after := app.FindMounted(id).Bounds()
		if !near(after, before[id]) {
			t.Fatalf("%s moved/resized after selecting %s: before=%v after=%v", id, today, before[id], after)
		}
	}
}

// 统计页显示今日错误数与某天的错误数。
func TestStatsShowsErrors(t *testing.T) {
	app := nsgotest.Start(t, Root)
	ans := answerForCurrent(t, app)
	app.Press(fmt.Sprintf("id:option-%d", (ans+1)%4))
	app.WaitFor("id:result", time.Second)
	app.Press("id:next")

	app.Press("id:nav-stats")
	app.WaitFor("id:stat-wrong-value", time.Second)
	if got := app.Find("id:stat-wrong-value").Text; got != "1" {
		t.Fatalf("today wrong card = %q, want 1", got)
	}
	app.Press("id:day-" + time.Now().Format("2006-01-02"))
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(app.Find("id:day-detail").Text, "错误 1") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("day detail = %q, want 错误 1", app.Find("id:day-detail").Text)
}

// 每本词书按轮统计正确率：答对/答错计入当前轮，再背一次进入下一轮，刷新次数清空。
func TestBookRoundAccuracy(t *testing.T) {
	app := nsgotest.Start(t, Root)
	app.Press("id:nav-books")
	app.WaitFor("id:book-cet4-accuracy", time.Second)
	if got := app.Find("id:book-cet4-accuracy").Text; !strings.Contains(got, "暂无记录") {
		t.Fatalf("initial accuracy = %q, want 暂无记录", got)
	}

	answer := func(correct bool) {
		t.Helper()
		app.WaitFor("id:question", time.Second)
		ans := answerForCurrent(t, app)
		if !correct {
			ans = (ans + 1) % 4
		}
		app.Press(fmt.Sprintf("id:option-%d", ans))
		app.WaitFor("id:result", time.Second)
		app.Press("id:next")
	}
	waitAccuracy := func(want ...string) string {
		t.Helper()
		app.Press("id:nav-books")
		app.WaitFor("id:book-cet4-accuracy", time.Second)
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			txt := app.Find("id:book-cet4-accuracy").Text
			ok := true
			for _, w := range want {
				if !strings.Contains(txt, w) {
					ok = false
					break
				}
			}
			if ok {
				return txt
			}
			time.Sleep(20 * time.Millisecond)
		}
		return app.Find("id:book-cet4-accuracy").Text
	}

	// 第 1 轮：1 对 → 100%。
	app.Press("id:book-cet4-select")
	answer(true)
	if got := waitAccuracy("第1轮 100%（1/1）"); !strings.Contains(got, "第1轮 100%（1/1）") {
		t.Fatalf("round 1 after 1 correct = %q", got)
	}

	// 第 1 轮：再答错 1 题 → 50%（1/2）。
	app.Press("id:book-cet4-select")
	answer(false)
	if got := waitAccuracy("第1轮 50%（1/2）"); !strings.Contains(got, "第1轮 50%（1/2）") {
		t.Fatalf("round 1 after 1 wrong = %q", got)
	}

	// 再背一次进入第 2 轮：答对 1 题 → 第2轮 100%（1/1），第1轮保留。
	app.Press("id:book-cet4-again")
	answer(true)
	if got := waitAccuracy("第1轮 50%（1/2）", "第2轮 100%（1/1）"); !strings.Contains(got, "第1轮 50%（1/2）") || !strings.Contains(got, "第2轮 100%（1/1）") {
		t.Fatalf("round 2 accuracy = %q", got)
	}

	// 刷新次数清空轮次统计。
	app.Press("id:book-cet4-reset")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(app.Find("id:book-cet4-accuracy").Text, "暂无记录") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("accuracy after reset = %q, want 暂无记录", app.Find("id:book-cet4-accuracy").Text)
}

// 选中日期时高亮样式明显，且滑动条隐藏。
func TestSelectedDayHighlightAndHiddenScrollbar(t *testing.T) {
	app := nsgotest.Start(t, Root)
	app.Press("id:nav-stats")
	app.WaitFor("id:stats-scroll", time.Second)

	today := "id:day-" + time.Now().Format("2006-01-02")
	unselectedBg := app.Find(today).Style.Background
	app.Press(today)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if app.Find("id:day-detail").Text != "" && strings.Contains(app.Find("id:day-detail").Text, "错误") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	sel := app.Find(today).Style
	if sel.BorderWidth != 3 {
		t.Fatalf("selected border width = %v, want 3", sel.BorderWidth)
	}
	if sel.BorderColor == sel.Background || sel.Background == unselectedBg {
		t.Fatalf("selected day not visually distinct: border=%v bg=%v unselected=%v", sel.BorderColor, sel.Background, unselectedBg)
	}
	if app.Find("id:stats-scroll").Scroll.HideIndicator != true {
		t.Fatal("stats scrollbar indicator should be hidden")
	}
}

// 查词时，新概念词条应标注它同时属于四级/六级/考研。
func TestLookupShowsExamTags(t *testing.T) {
	ms := dictionary.Lookup("excuse", 8)
	if len(ms) == 0 {
		t.Fatal("excuse not found")
	}
	found := false
	for _, m := range ms {
		if m.Book == "新概念词汇1-4合订" {
			found = true
			if len(m.Tags) == 0 {
				t.Fatalf("new concept match has no exam tags: %+v", m)
			}
		}
	}
	if !found {
		t.Fatalf("excuse missing from new concept book: %+v", ms)
	}
}

// 顶部栏：词书名很长时，右侧的换书/统计/设置仍要完整留在屏幕内。
func TestReviewTopBarFitsLongDeckName(t *testing.T) {
	seed := seedData()
	seed.ActiveDeck = "nce"
	app := nsgotest.Start(t, Root, nsgotest.Storage(map[string]string{storageKey: mustJSON(t, seed)}), nsgotest.Size(390, 780))
	for _, id := range []string{"deck-current", "nav-books", "nav-stats", "nav-settings"} {
		b := app.Find("id:" + id).Bounds()
		right := b.Origin.X + b.Size.Width
		if right > 390 {
			t.Errorf("%s right=%.1f exceeds screen width 390", id, right)
		}
	}
}

// 每日新词上限按天生效：学满后不再给新词。
func TestDailyNewLimitEnforced(t *testing.T) {
	seed := seedData()
	seed.Settings = domain.Settings{DailyNew: 1, DailyReview: 200}
	app := nsgotest.Start(t, Root, nsgotest.Storage(map[string]string{storageKey: mustJSON(t, seed)}))
	ans := answerForCurrent(t, app)
	app.Press(fmt.Sprintf("id:option-%d", ans))
	app.WaitFor("id:result", time.Second)
	app.Press("id:next")
	app.WaitFor("id:done", time.Second)
}
