package dictionary

import (
	"strings"
	"testing"
	"unicode"
)

func wordsOf(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) })
}

func isSingleWord(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

// 例句必须真的用到该词（或其屈折/副词形式）。
// 历史上 exampleIndex 是按“包含子串”生成的，短词会配到别的词的例句
// （ad→add、ban→band、bee→beer…），这个测试守住这一类错误。
func TestExamplesMentionHeadword(t *testing.T) {
	seen := map[string]bool{}
	for _, b := range Books() {
		for _, e := range b.Entries {
			w := strings.TrimSpace(e.Word)
			if !isSingleWord(w) {
				continue
			}
			key := strings.ToLower(w)
			if seen[key] {
				continue
			}
			seen[key] = true
			set := inflectedForms(w)
			hit := false
			for _, ex := range ExamplesOf(w) {
				for _, tw := range wordsOf(ex.En) {
					if set[tw] {
						hit = true
						break
					}
				}
				if hit {
					break
				}
			}
			if !hit {
				t.Errorf("%s %q 的例句没有用到该词: %q", b.ID, w, ExamplesOf(w)[0].En)
			}
		}
	}
}

// 词形变化必须是真实派生，不能是“含该串的别的词”（it→emit、ad→dead）。
func TestFormsArePlausible(t *testing.T) {
	seen := map[string]bool{}
	for _, b := range Books() {
		for _, e := range b.Entries {
			w := strings.TrimSpace(e.Word)
			if !isSingleWord(w) {
				continue
			}
			key := strings.ToLower(w)
			if seen[key] {
				continue
			}
			seen[key] = true
			for _, f := range FormsOf(w) {
				if !plausibleForm(w, f) {
					t.Errorf("%q 的词形 %q 不是合理派生", w, f)
				}
			}
		}
	}
	for _, w := range []string{"it", "ad", "as", "at", "in", "on", "do", "go", "be"} {
		if fs := FormsOf(w); len(fs) != 0 {
			t.Errorf("短词 %q 不应显示词形变化，得到 %v", w, fs)
		}
	}
}

// 小写常用词不能被缩写义覆盖（如 it = 信息技术）。
func TestNoLowercaseAbbrWords(t *testing.T) {
	for _, b := range Books() {
		for _, e := range b.Entries {
			w := strings.TrimSpace(e.Word)
			if !isSingleWord(w) || w != strings.ToLower(w) {
				continue
			}
			if strings.HasPrefix(strings.TrimSpace(e.Meaning), "abbr.") {
				t.Errorf("%s %q 的释义被缩写义覆盖: %s", b.ID, w, e.Meaning)
			}
		}
	}
}

// 专有名词必须首字母大写。
func TestProperNounsCapitalized(t *testing.T) {
	proper := map[string]string{
		"africa": "Africa", "african": "African", "america": "America",
		"american": "American", "april": "April", "asia": "Asia",
		"asian": "Asian", "august": "August", "australia": "Australia",
		"australian": "Australian", "march": "March", "jewish": "Jewish",
		"catholic": "Catholic",
	}
	for _, b := range Books() {
		for _, e := range b.Entries {
			lw := strings.ToLower(strings.TrimSpace(e.Word))
			if exp, ok := proper[lw]; ok && e.Word != exp {
				t.Errorf("%s 专有名词 %q 未大写（应为 %q）", b.ID, e.Word, exp)
			}
		}
	}
}

// 大写 IT 应作为独立的“信息技术”缩写词条可查，同时小写 it 仍是代词。
func TestITAbbreviationLookup(t *testing.T) {
	hasAbbr := false
	for _, m := range Lookup("IT", 8) {
		if m.Word == "IT" && strings.Contains(m.Meaning, "信息技术") {
			hasAbbr = true
			if len(m.Examples) < 3 {
				t.Errorf("IT 应至少有 3 条例句，got %d", len(m.Examples))
			}
		}
	}
	if !hasAbbr {
		t.Fatal("查词 IT 未返回“信息技术”缩写词条")
	}
	for _, m := range Lookup("it", 8) {
		if m.Word == "it" && strings.Contains(m.Meaning, "信息技术") {
			t.Errorf("小写 it 不应带信息技术释义: %+v", m)
		}
	}
}
