// Package quiz 处理选择题卡片的选项与判分。
//
// 选择题数据存在 Card.Extra 里：options 是选项文本数组，answer 是正确答案
// （下标或选项文本）。Extra 是 map[string]any，经过一次 JSON 往返后数字
// 会变成 float64、数组会变成 []any，因此这里用类型开关同时兼容"原始"
// 与"往返后"两种形态。
package quiz

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"example.com/easywords/internal/domain"
)

// Options 返回选项文本；没有 options 字段时返回 nil。
func Options(c domain.Card) []string {
	v, ok := c.Extra["options"]
	if !ok || v == nil {
		return nil
	}
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			out = append(out, fmt.Sprint(e))
		}
		return out
	}
	return nil
}

// AnswerIndex 返回正确选项的下标；无法确定时返回 -1。
//
// answer 可以是：
//   - 整数下标（int / int64 / float64）
//   - 数字字符串（"1"）
//   - 选项文本（按去空白、大小写不敏感匹配）
func AnswerIndex(c domain.Card) int {
	v, ok := c.Extra["answer"]
	if !ok || v == nil {
		return -1
	}
	opts := Options(c)
	inRange := func(i int) int {
		if i >= 0 && i < len(opts) {
			return i
		}
		return -1
	}
	switch t := v.(type) {
	case int:
		return inRange(t)
	case int64:
		return inRange(int(t))
	case float64:
		return inRange(int(t))
	case string:
		s := strings.TrimSpace(t)
		if i, err := strconv.Atoi(s); err == nil {
			return inRange(i)
		}
		for i, o := range opts {
			if strings.EqualFold(strings.TrimSpace(o), s) {
				return i
			}
		}
	}
	return -1
}

// Correct 判断所选项是否为正确答案。答案不可判定时返回 false。
func Correct(c domain.Card, chosen int) bool {
	ai := AnswerIndex(c)
	return ai >= 0 && chosen == ai
}

// AnswerText 返回正确选项文本，用于答错后的提示；无法确定时返回 ""。
func AnswerText(c domain.Card) string {
	opts := Options(c)
	if i := AnswerIndex(c); i >= 0 && i < len(opts) {
		return opts[i]
	}
	return ""
}

// wordOptionCount 是单词选择题的选项数（1 正确 + 3 干扰）。
const wordOptionCount = 4

// latinParen 匹配带拉丁字母的括注，例如 "(abode,abided)"、"(honour)"、"(pl)"。
var latinParen = regexp.MustCompile(`[（(][^（()）]*[A-Za-z][^（()）]*[)）]`)

// equalsGloss 匹配 "= Saint Bernard" 这类等同说明。
var equalsGloss = regexp.MustCompile(`=\s*[A-Za-z][^；;，,]*`)

// CleanOption 把释义里的英文括注去掉，让选择题选项只显示中文释义。
// 例如 "vi.(abode,abided)(by)遵守;坚持" → "vi.遵守;坚持"，
// "n.(honour)尊敬,敬意" → "n.尊敬,敬意"。
func CleanOption(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	original := s
	s = latinParen.ReplaceAllString(s, "")
	s = equalsGloss.ReplaceAllString(s, "")
	// 删除后可能留下空括号或连续标点。
	for _, pair := range [][2]string{{"()", ""}, {"（）", ""}, {"；；", "；"}, {";;", ";"}, {"，，", "，"}, {",,", ","}} {
		for strings.Contains(s, pair[0]) {
			s = strings.ReplaceAll(s, pair[0], pair[1])
		}
	}
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Trim(s, "；;，,、 ")
	if s == "" || !hasCJK(s) {
		// 清理后什么都不剩（如纯英文条目），保留原释义。
		return strings.Join(strings.Fields(strings.TrimSpace(original)), " ")
	}
	return s
}

// hasCJK 报告字符串里是否含有汉字。
func hasCJK(s string) bool {
	for _, r := range s {
		if r >= 0x4e00 && r <= 0x9fff {
			return true
		}
	}
	return false
}

// WordOptions 为一张单词卡生成四选一：正确项是它的释义(back)，干扰项取自
// 同一学习集合里其它单词的释义。出题是确定性的——同样的卡片与候选池总是
// 得到同样的选项顺序，避免每次重绘题目选项乱跳；正确答案的位置由卡片 ID
// 的哈希决定，不会永远落在第一项。
func WordOptions(card domain.Card, pool []domain.Card) ([]string, int) {
	correct := CleanOption(strings.TrimSpace(card.Back))
	if correct == "" {
		return []string{card.Back}, 0
	}
	seen := map[string]bool{norm(correct): true}
	type cand struct {
		key  uint64
		text string
	}
	var cands []cand
	for _, c := range pool {
		if c.ID == card.ID {
			continue
		}
		b := CleanOption(strings.TrimSpace(c.Back))
		// 干扰项必须是有汉字的释义，纯英文条目（如专名）不适合当选项。
		if b == "" || !hasCJK(b) || seen[norm(b)] {
			continue
		}
		seen[norm(b)] = true
		cands = append(cands, cand{key: hashString(card.ID + "|" + b), text: b})
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].key < cands[j].key })

	want := wordOptionCount - 1
	if len(cands) < want {
		want = len(cands)
	}
	picked := make([]string, 0, want)
	for i := 0; i < want; i++ {
		picked = append(picked, cands[i].text)
	}

	total := len(picked) + 1
	pos := int(hashString(card.ID) % uint64(total))
	opts := make([]string, 0, total)
	di := 0
	for i := 0; i < total; i++ {
		if i == pos {
			opts = append(opts, correct)
			continue
		}
		opts = append(opts, picked[di])
		di++
	}
	return opts, pos
}

func norm(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// hashString 是 FNV-1a，用来做稳定且分布均匀的确定性排序/定位。
func hashString(s string) uint64 {
	const offset64, prime64 = 1469598103934665603, 1099511628211
	h := uint64(offset64)
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= prime64
	}
	return h
}
