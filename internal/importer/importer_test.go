package importer

import (
	"strings"
	"testing"

	"example.com/easywords/internal/domain"
)

func TestCSVPositional(t *testing.T) {
	in := "serendipity,意外的好运,the day serendipity struck\nephemeral,短暂的,\n"
	res, err := ImportCSV(strings.NewReader(in), Options{DeckID: "d1", IDPrefix: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 2 {
		t.Fatalf("got %d cards, want 2", len(res.Cards))
	}
	c := res.Cards[0]
	if c.Front != "serendipity" || c.Back != "意外的好运" {
		t.Fatalf("card = %+v", c)
	}
	if c.DeckID != "d1" || c.ID != "x-1" || c.Mode != domain.ModeWord {
		t.Fatalf("metadata wrong: %+v", c)
	}
	if got, _ := c.Extra["example"].(string); got != "the day serendipity struck" {
		t.Fatalf("example = %q", got)
	}
	// 第二行没有例句，Extra 应为空。
	if res.Cards[1].Extra != nil {
		t.Fatalf("empty example should leave Extra nil, got %+v", res.Cards[1].Extra)
	}
}

func TestCSVHeaderMapping(t *testing.T) {
	in := "Word,Definition,Example\nresilient,有韧性,a resilient economy\n"
	res, err := ImportCSV(strings.NewReader(in), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 1 {
		t.Fatalf("got %d cards, want 1 (header must not become a card)", len(res.Cards))
	}
	if res.Cards[0].Front != "resilient" || res.Cards[0].Back != "有韧性" {
		t.Fatalf("header mapping wrong: %+v", res.Cards[0])
	}
}

// 表头顺序颠倒也要按名字映射，而不是按位置。
func TestCSVHeaderReordered(t *testing.T) {
	in := "释义,单词\n短暂的,ephemeral\n"
	res, err := ImportCSV(strings.NewReader(in), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 1 || res.Cards[0].Front != "ephemeral" || res.Cards[0].Back != "短暂的" {
		t.Fatalf("reordered header mapping wrong: %+v", res.Cards)
	}
}

// 缺背面或重复正面的行被跳过并记录行号，但不影响其它行。
func TestCSVSkipsBadAndDuplicateRows(t *testing.T) {
	in := "front,back\nok,good\nonlyfront,\nok,duplicate back\n"
	res, err := ImportCSV(strings.NewReader(in), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 1 || res.Cards[0].Front != "ok" {
		t.Fatalf("cards = %+v, want just the first ok", res.Cards)
	}
	if len(res.SkippedRows) != 2 {
		t.Fatalf("skipped = %v, want 2 rows", res.SkippedRows)
	}
}

func TestJSONObjects(t *testing.T) {
	in := `[{"front":"alpha","back":"甲","extra":"ex","tags":["g"]},{"front":"beta","back":"乙"}]`
	res, err := ImportJSON(strings.NewReader(in), Options{DeckID: "d"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 2 {
		t.Fatalf("got %d cards", len(res.Cards))
	}
	if res.Cards[0].Tags[0] != "g" || res.Cards[0].Extra["example"] != "ex" {
		t.Fatalf("card0 = %+v", res.Cards[0])
	}
}

func TestJSONTuples(t *testing.T) {
	in := `[["alpha","甲"],["beta","乙","例句"]]`
	res, err := ImportJSON(strings.NewReader(in), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 2 || res.Cards[1].Extra["example"] != "例句" {
		t.Fatalf("tuple import wrong: %+v", res.Cards)
	}
}

func TestJSONWrapper(t *testing.T) {
	in := `{"cards":[{"front":"a","back":"1"}]}`
	res, err := ImportJSON(strings.NewReader(in), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 1 {
		t.Fatalf("wrapper not unwrapped: %+v", res)
	}
}

func TestImportAutoDetect(t *testing.T) {
	csvLike := "a,1\nb,2\n"
	res, err := Import(strings.NewReader(csvLike), Options{})
	if err != nil || len(res.Cards) != 2 {
		t.Fatalf("csv autodetect: %v %+v", err, res)
	}
	jsonLike := `[{"front":"a","back":"1"}]`
	res, err = Import(strings.NewReader(jsonLike), Options{})
	if err != nil || len(res.Cards) != 1 {
		t.Fatalf("json autodetect: %v %+v", err, res)
	}
}

func TestImportEmptyErrors(t *testing.T) {
	if _, err := Import(strings.NewReader("   \n"), Options{}); err == nil {
		t.Fatal("empty input should error")
	}
}

func TestJSONEmptyArrayErrors(t *testing.T) {
	if _, err := ImportJSON(strings.NewReader("[]"), Options{}); err == nil {
		t.Fatal("empty JSON array should error")
	}
}

// CSV 首行的 BOM 必须被去掉，否则第一个正面会带不可见前缀。
func TestImportStripsBOM(t *testing.T) {
	in := "\ufefffront,back\nword,meaning\n"
	res, err := Import(strings.NewReader(in), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 1 || res.Cards[0].Front != "word" {
		t.Fatalf("BOM not stripped: %+v", res.Cards)
	}
}

// 选择题：JSON 对象带 options + answer(下标) 时应写入 Extra。
func TestJSONQuizOptionsAnswerIndex(t *testing.T) {
	in := `[{"front":"1+1=?","back":"2","options":["1","2","3"],"answer":1}]`
	res, err := ImportJSON(strings.NewReader(in), Options{Mode: domain.ModeQuiz})
	if err != nil || len(res.Cards) != 1 {
		t.Fatalf("import failed: %v %+v", err, res)
	}
	c := res.Cards[0]
	if c.Mode != domain.ModeQuiz {
		t.Fatalf("mode = %q", c.Mode)
	}
	if opts, ok := c.Extra["options"].([]string); !ok || len(opts) != 3 {
		t.Fatalf("options = %#v", c.Extra["options"])
	}
	if idx, ok := c.Extra["answer"].(int); !ok || idx != 1 {
		t.Fatalf("answer = %#v, want int 1", c.Extra["answer"])
	}
}

// 选择题：answer 用选项文本也可。
func TestJSONQuizAnswerText(t *testing.T) {
	in := `[{"front":"天空的颜色","back":"蓝","options":["红","蓝"],"answer":"蓝"}]`
	res, err := ImportJSON(strings.NewReader(in), Options{Mode: domain.ModeQuiz})
	if err != nil || len(res.Cards) != 1 {
		t.Fatalf("import failed: %v", err)
	}
	if s, ok := res.Cards[0].Extra["answer"].(string); !ok || s != "蓝" {
		t.Fatalf("answer text = %#v", res.Cards[0].Extra["answer"])
	}
}
