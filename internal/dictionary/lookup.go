package dictionary

import "strings"

// Match 是本地词典的一条查询结果。
type Match struct {
	Book string
	// Tag 是简短标签：CET4 / CET6 / 考研，便于一眼看出词属于哪本词书。
	Tag       string
	Word      string
	IPA       string
	Meaning   string
	Examples  []Example
	Thesaurus Thesaurus
	Similar   []string
	Forms     []string
	// Tags 是这个词所属的考试词表（四级 / 六级 / 考研），用于新概念词条标注。
	Tags []string
}

// bookTag 把词书 ID 映射成简短标签。
func bookTag(id string) string {
	switch id {
	case "cet4":
		return "CET4"
	case "cet6":
		return "CET6"
	case "kaoyan":
		return "考研"
	case "nce":
		return "新概念1-4"
	case "nce_new":
		return "新概念新增"
	case "tem8":
		return "专八"
	case "tem8_new":
		return "专八新增"
	}
	return ""
}

func hasCJK(s string) bool {
	for _, r := range s {
		if r >= 0x4e00 && r <= 0x9fff {
			return true
		}
	}
	return false
}

// RelatedMeaning 返回相关词（近义词、反义词、发音相近词、词形变化）的简明
// 中文释义。索引里没有时，剥离所有格与常见词尾后回退到词干释义。
func RelatedMeaning(word string) string {
	w := strings.ToLower(strings.TrimSpace(word))
	if w == "" {
		return ""
	}
	if m, ok := relatedMeaningIndex[w]; ok {
		return m
	}
	if base, ok := strings.CutSuffix(w, "'s"); ok {
		return RelatedMeaning(base)
	}
	if base, ok := strings.CutSuffix(w, "s'"); ok {
		return RelatedMeaning(base)
	}
	for _, suffix := range []string{"s", "es", "ed", "d", "ing", "ly", "ment", "ness", "tion", "ation", "er", "est"} {
		if base, ok := strings.CutSuffix(w, suffix); ok && base != "" {
			if m, ok := relatedMeaningIndex[base]; ok {
				return m
			}
			// 双写辅音（stopped → stop）
			if n := len(base); n > 1 && base[n-1] == base[n-2] {
				if m, ok := relatedMeaningIndex[base[:n-1]]; ok {
					return m
				}
			}
		}
	}
	// -e 结尾加 ing/ed 的情形（making → make）
	if m, ok := relatedMeaningIndex[w+"e"]; ok {
		return m
	}
	return ""
}

// Lookup 在内置词书里查单词/短语。
//   - 英文：按词面精确匹配（忽略大小写）。
//   - 中文：按释义包含匹配（最多 max 条）。
//
// max<=0 表示不限制条数。结果带音标、例句、近反义词、近音词与词形变化（如有）。
func Lookup(q string, max int) []Match {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil
	}
	lower := strings.ToLower(q)
	cjk := hasCJK(q)
	var out []Match
	seen := map[string]bool{}
	for _, b := range builtinBooks {
		for _, e := range b.Entries {
			if cjk {
				if !strings.Contains(e.Meaning, q) {
					continue
				}
			} else if strings.ToLower(e.Word) != lower {
				continue
			}
			key := strings.ToLower(e.Word) + "|" + b.Name
			if seen[key] {
				continue
			}
			seen[key] = true
			ipa := e.IPA
			if ipa == "" {
				ipa = IPA(e.Word)
			}
			m := Match{
				Book:      b.Name,
				Tag:       bookTag(b.ID),
				Word:      e.Word,
				IPA:       ipa,
				Meaning:   e.Meaning,
				Examples:  ExamplesOf(e.Word),
				Thesaurus: ThesaurusOf(e.Word),
				Similar:   SimilarOf(e.Word),
				Forms:     FormsOf(e.Word),
				Tags:      append([]string(nil), e.Tags...),
			}
			out = append(out, m)
			if max > 0 && len(out) >= max {
				return out
			}
		}
	}
	// 补充词条（如大写缩写 IT）只用于英文查询。
	if !cjk {
		out = append(out, suppMatches(lower)...)
	}
	return out
}
