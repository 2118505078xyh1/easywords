package quiz

import (
	"strings"
	"testing"

	"example.com/easywords/internal/domain"
)

func card(extra map[string]any) domain.Card {
	return domain.Card{ID: "q", Mode: domain.ModeQuiz, Extra: extra}
}

func TestOptionsBothShapes(t *testing.T) {
	a := card(map[string]any{"options": []string{"红", "绿"}})
	if got := Options(a); len(got) != 2 || got[0] != "红" {
		t.Fatalf("[]string options = %v", got)
	}
	// JSON 往返后是 []any
	b := card(map[string]any{"options": []any{"红", "绿"}})
	if got := Options(b); len(got) != 2 || got[1] != "绿" {
		t.Fatalf("[]any options = %v", got)
	}
	if Options(card(map[string]any{})) != nil {
		t.Fatal("missing options should be nil")
	}
}

func TestAnswerIndexNumeric(t *testing.T) {
	opts := []string{"a", "b", "c"}
	for _, ans := range []any{1, int64(1), float64(1)} {
		c := card(map[string]any{"options": opts, "answer": ans})
		if got := AnswerIndex(c); got != 1 {
			t.Fatalf("answer %T(%v) -> %d, want 1", ans, ans, got)
		}
	}
	// 字符串数字
	if got := AnswerIndex(card(map[string]any{"options": opts, "answer": "2"})); got != 2 {
		t.Fatalf("numeric string answer -> %d, want 2", got)
	}
}

func TestAnswerIndexByText(t *testing.T) {
	opts := []string{"Red", "Green", "Blue"}
	c := card(map[string]any{"options": opts, "answer": "green"}) // 大小写不敏感
	if got := AnswerIndex(c); got != 1 {
		t.Fatalf("text answer -> %d, want 1", got)
	}
}

func TestAnswerOutOfRange(t *testing.T) {
	c := card(map[string]any{"options": []string{"a", "b"}, "answer": 9})
	if got := AnswerIndex(c); got != -1 {
		t.Fatalf("out-of-range answer -> %d, want -1", got)
	}
}

func TestCorrect(t *testing.T) {
	c := card(map[string]any{"options": []string{"a", "b", "c"}, "answer": 1})
	if !Correct(c, 1) {
		t.Fatal("chosen 1 should be correct")
	}
	if Correct(c, 0) {
		t.Fatal("chosen 0 should be wrong")
	}
	// 无法判定答案时不应误判为正确。
	unknown := card(map[string]any{"options": []string{"a"}})
	if Correct(unknown, 0) {
		t.Fatal("unknown answer must not be judged correct")
	}
}

func TestAnswerText(t *testing.T) {
	c := card(map[string]any{"options": []string{"a", "b", "c"}, "answer": 2})
	if got := AnswerText(c); got != "c" {
		t.Fatalf("answer text = %q, want c", got)
	}
}

func TestWordOptionsFourChoices(t *testing.T) {
	card := domain.Card{ID: "w1", Mode: domain.ModeWord, Front: "alpha", Back: "甲"}
	pool := []domain.Card{
		card,
		{ID: "w2", Back: "乙"}, {ID: "w3", Back: "丙"}, {ID: "w4", Back: "丁"}, {ID: "w5", Back: "戊"},
	}
	opts, answer := WordOptions(card, pool)
	if len(opts) != 4 {
		t.Fatalf("options = %v, want 4", opts)
	}
	if answer < 0 || answer >= 4 || opts[answer] != "甲" {
		t.Fatalf("answer idx %d -> %q, want 甲", answer, opts[answer])
	}
	seen := map[string]bool{}
	for _, o := range opts {
		if seen[o] {
			t.Fatalf("duplicate option %q in %v", o, opts)
		}
		seen[o] = true
	}
}

func TestWordOptionsDeterministic(t *testing.T) {
	card := domain.Card{ID: "w1", Back: "甲"}
	pool := []domain.Card{card, {ID: "w2", Back: "乙"}, {ID: "w3", Back: "丙"}, {ID: "w4", Back: "丁"}, {ID: "w5", Back: "戊"}}
	o1, a1 := WordOptions(card, pool)
	o2, a2 := WordOptions(card, pool)
	if a1 != a2 || len(o1) != len(o2) {
		t.Fatalf("not deterministic: %v/%d vs %v/%d", o1, a1, o2, a2)
	}
	for i := range o1 {
		if o1[i] != o2[i] {
			t.Fatalf("option order changed between calls: %v vs %v", o1, o2)
		}
	}
}

// 干扰项不足时也要能用，且正确答案仍可定位。
func TestWordOptionsFewDistractors(t *testing.T) {
	card := domain.Card{ID: "w1", Back: "唯一"}
	opts, answer := WordOptions(card, []domain.Card{card})
	if len(opts) != 1 || opts[0] != "唯一" || answer != 0 {
		t.Fatalf("single-option case = %v/%d", opts, answer)
	}
}

// 正确答案不应永远落在 0，否则用户能靠位置蒙。
func TestWordOptionsAnswerPositionVaries(t *testing.T) {
	pool := []domain.Card{{ID: "x1", Back: "乙"}, {ID: "x2", Back: "丙"}, {ID: "x3", Back: "丁"}, {ID: "x4", Back: "戊"}}
	positions := map[int]bool{}
	for _, id := range []string{"w1", "w2", "w3", "w4", "w5", "w6", "w7", "w8"} {
		card := domain.Card{ID: id, Back: "甲"}
		_, a := WordOptions(card, append(pool, card))
		positions[a] = true
	}
	if len(positions) < 2 {
		t.Fatalf("answer position did not vary across cards: %v", positions)
	}
}

// 选项应去掉英文括注，只留中文释义。
func TestCleanOptionStripsLatinGloss(t *testing.T) {
	cases := map[string]string{
		"vi.(abode,abided)(by)遵守;坚持;vt.忍受,容忍": "vi.遵守;坚持;vt.忍受,容忍",
		"n.(honour)尊敬,敬意,荣誉,光荣 v. 尊敬":         "n.尊敬,敬意,荣誉,光荣 v. 尊敬",
		"v.(使)逐步增长(或发展)":                      "v.(使)逐步增长(或发展)",
	}
	for in, want := range cases {
		if got := CleanOption(in); got != want {
			t.Errorf("CleanOption(%q) = %q, want %q", in, got, want)
		}
	}
	// 纯英文条目清理后没有中文，应原样保留，不能变成空字符串。
	en := "= Saint Bernard (dog) ；= Great St. Bernard (Pass)"
	if got := CleanOption(en); got == "" || !strings.Contains(got, "Saint Bernard") {
		t.Errorf("CleanOption(%q) = %q, want original text", en, got)
	}
}

// 干扰项不应是没有中文释义的纯英文条目。
func TestWordOptionsSkipNonChineseDistractors(t *testing.T) {
	card := domain.Card{ID: "w1", Back: "甲"}
	pool := []domain.Card{card,
		{ID: "w2", Back: "= Saint Bernard (dog)"},
		{ID: "w3", Back: "乙"},
		{ID: "w4", Back: "丙"},
	}
	opts, answer := WordOptions(card, pool)
	for _, o := range opts {
		if strings.Contains(o, "Saint Bernard") {
			t.Fatalf("non-Chinese distractor leaked into options: %v", opts)
		}
	}
	if answer < 0 || answer >= len(opts) || opts[answer] != "甲" {
		t.Fatalf("answer %d -> %v", answer, opts)
	}
}
