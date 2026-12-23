// Package importer 把外部词表/题库（CSV 或 JSON）解析成内部 Card。
//
// 它刻意不碰文件系统与 UI：只接收 io.Reader，方便单测，也方便将来接
// 文件选择器或剪贴板。解析策略偏宽容：能识别的表头就用表头映射列，
// 识别不到就按"正面,背面,例句"的位置约定；坏行被跳过并记下行号，
// 不让一行脏数据毁掉整份导入。
package importer

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"example.com/easywords/internal/domain"
)

// Options 控制导入行为。
type Options struct {
	// DeckID 是新卡归属的卡组；为空时使用 "imported"。
	DeckID string
	// IDPrefix 是生成 ID 的前缀；为空时使用 "imp"。
	IDPrefix string
	// Mode 是卡片模式；为空时按单词处理。
	Mode domain.Mode
}

func (o Options) normalized() Options {
	if o.DeckID == "" {
		o.DeckID = "imported"
	}
	if o.IDPrefix == "" {
		o.IDPrefix = "imp"
	}
	if o.Mode == "" {
		o.Mode = domain.ModeWord
	}
	return o
}

// Result 是一次导入的产物。
type Result struct {
	Cards []domain.Card
	// SkippedRows 是被跳过的行号（CSV 为数据行序号，JSON 为数组下标+1）。
	// 它们要么缺正面/背面，要么与前面重复。
	SkippedRows []int
}

// Import 根据内容首个非空白字符自动选择 JSON 或 CSV 解析。
func Import(r io.Reader, opts Options) (Result, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return Result{}, err
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return Result{}, fmt.Errorf("导入内容为空")
	}
	switch trimmed[0] {
	case '[', '{':
		return ImportJSON(strings.NewReader(trimmed), opts)
	default:
		return ImportCSV(strings.NewReader(strings.TrimPrefix(string(data), "\ufeff")), opts)
	}
}

// 表头别名：大小写不敏感，覆盖常见中英文写法。
var (
	headerFront = []string{"front", "word", "term", "question", "正面", "单词", "词", "题目"}
	headerBack  = []string{"back", "meaning", "definition", "answer", "释义", "答案", "意思", "解释"}
	headerExtra = []string{"extra", "example", "note", "例句", "备注", "补充"}
)

func headerIndex(cells []string, aliases []string) int {
	for i, cell := range cells {
		key := strings.ToLower(strings.TrimSpace(cell))
		for _, alias := range aliases {
			if key == alias {
				return i
			}
		}
	}
	return -1
}

// ImportCSV 解析 CSV。第一行若是可识别的表头就据其映射列，否则按位置
// 约定（正面,背面,例句）。UTF-8 BOM 会被去除。
func ImportCSV(r io.Reader, opts Options) (Result, error) {
	opts = opts.normalized()
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1 // 允许变长，短行按缺失处理
	cr.TrimLeadingSpace = true

	records, err := cr.ReadAll()
	if err != nil {
		return Result{}, fmt.Errorf("CSV 解析失败: %w", err)
	}
	if len(records) == 0 {
		return Result{}, fmt.Errorf("CSV 没有内容")
	}

	frontIdx, backIdx, extraIdx := 0, 1, 2
	dataStart := 0
	if fi := headerIndex(records[0], headerFront); fi >= 0 {
		frontIdx = fi
		backIdx = headerIndex(records[0], headerBack)
		extraIdx = headerIndex(records[0], headerExtra)
		dataStart = 1
	}

	res := Result{}
	seen := map[string]bool{}
	pick := func(cells []string, idx int) string {
		if idx < 0 || idx >= len(cells) {
			return ""
		}
		return strings.TrimSpace(cells[idx])
	}
	for i := dataStart; i < len(records); i++ {
		rowNo := i - dataStart + 1
		front := pick(records[i], frontIdx)
		back := pick(records[i], backIdx)
		extra := pick(records[i], extraIdx)
		if front == "" && back == "" && extra == "" {
			continue // 纯空行不计入跳过
		}
		card, ok := makeCard(front, back, extra, opts, len(res.Cards)+1)
		if !ok || seen[normKey(front)] {
			res.SkippedRows = append(res.SkippedRows, rowNo)
			continue
		}
		seen[normKey(front)] = true
		res.Cards = append(res.Cards, card)
	}
	return res, nil
}

// jsonEntry 是 JSON 对象形式的输入。
type jsonEntry struct {
	Front string   `json:"front"`
	Back  string   `json:"back"`
	Extra string   `json:"extra"`
	Tags  []string `json:"tags"`
	// Options / Answer 让 JSON 导入也能带选择题数据。
	// Answer 是 RawMessage：既可能是下标数字也可能是选项文本。
	Options []string        `json:"options"`
	Answer  json.RawMessage `json:"answer"`
}

// ImportJSON 解析 JSON。支持三种形态：
//   - 对象数组 [{front,back,extra,tags}, ...]
//   - 数组的数组 [["front","back","extra?"], ...]
//   - 包一层 {"cards":[...]}
func ImportJSON(r io.Reader, opts Options) (Result, error) {
	opts = opts.normalized()
	raw, err := io.ReadAll(r)
	if err != nil {
		return Result{}, err
	}
	var wrapper struct {
		Cards []json.RawMessage `json:"cards"`
	}
	var arr []json.RawMessage
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "{") {
		if err := json.Unmarshal(raw, &wrapper); err != nil {
			return Result{}, fmt.Errorf("JSON 解析失败: %w", err)
		}
		arr = wrapper.Cards
	} else {
		if err := json.Unmarshal(raw, &arr); err != nil {
			return Result{}, fmt.Errorf("JSON 解析失败: %w", err)
		}
	}

	res := Result{}
	seen := map[string]bool{}
	for i, item := range arr {
		rowNo := i + 1
		var front, back, extra string
		var tags []string
		var options []string
		var answer json.RawMessage
		if e := firstByte(item); e == '{' {
			var obj jsonEntry
			if err := json.Unmarshal(item, &obj); err != nil {
				res.SkippedRows = append(res.SkippedRows, rowNo)
				continue
			}
			front, back, extra, tags = obj.Front, obj.Back, obj.Extra, obj.Tags
			options, answer = obj.Options, obj.Answer
		} else {
			var tuple []string
			if err := json.Unmarshal(item, &tuple); err != nil {
				res.SkippedRows = append(res.SkippedRows, rowNo)
				continue
			}
			if len(tuple) > 0 {
				front = tuple[0]
			}
			if len(tuple) > 1 {
				back = tuple[1]
			}
			if len(tuple) > 2 {
				extra = tuple[2]
			}
		}
		card, ok := makeCard(front, back, extra, opts, len(res.Cards)+1)
		if !ok || seen[normKey(front)] {
			res.SkippedRows = append(res.SkippedRows, rowNo)
			continue
		}
		seen[normKey(front)] = true
		card.Tags = tags
		if len(options) > 0 {
			if card.Extra == nil {
				card.Extra = map[string]any{}
			}
			card.Extra["options"] = options
			card.Extra["answer"] = decodeAnswer(answer)
		}
		res.Cards = append(res.Cards, card)
	}
	if len(arr) == 0 {
		return Result{}, fmt.Errorf("JSON 里没有卡片")
	}
	return res, nil
}

// decodeAnswer 把 answer 的 RawMessage 解成 int（下标）或 string（选项文本）。
func decodeAnswer(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	var idx int
	if err := json.Unmarshal(raw, &idx); err == nil {
		return idx
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return nil
}

func firstByte(b []byte) byte {
	for _, c := range b {
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			continue
		}
		return c
	}
	return 0
}

func normKey(front string) string { return strings.ToLower(strings.TrimSpace(front)) }

// makeCard 校验并构造一张卡；缺正面或背面时返回 false 交给调用方跳过。
func makeCard(front, back, extra string, opts Options, seq int) (domain.Card, bool) {
	front = strings.TrimSpace(front)
	back = strings.TrimSpace(back)
	if front == "" || back == "" {
		return domain.Card{}, false
	}
	card := domain.Card{
		ID:     fmt.Sprintf("%s-%d", opts.IDPrefix, seq),
		DeckID: opts.DeckID,
		Mode:   opts.Mode,
		Front:  front,
		Back:   back,
	}
	if e := strings.TrimSpace(extra); e != "" {
		card.Extra = map[string]any{"example": e}
	}
	return card, true
}
