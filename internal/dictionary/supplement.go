package dictionary

import "strings"

// suppEntry 是不进入任何词书、仅供“查词”使用的补充词条。
// 用来容纳像 IT 这样与普通词同形但含义不同的大写缩写，避免和词书里的
// 小写词（it = 代词）在卡片、进度、去重上互相污染。
type suppEntry struct {
	word     string
	ipa      string
	meaning  string
	examples []Example
}

var suppEntries = []suppEntry{
	{
		word:    "IT",
		ipa:     "ˌaɪ ˈtiː",
		meaning: "n. 信息技术（Information Technology）",
		examples: []Example{
			{En: "She works in IT.", Zh: "她在信息技术行业工作。"},
			{En: "IT has changed the way we live.", Zh: "信息技术改变了我们的生活方式。"},
			{En: "The company invests heavily in IT.", Zh: "这家公司在信息技术上投入很大。"},
		},
	},
}

// suppMatches 返回与查询匹配的补充词条（按小写比较）。book 名固定为
// “常用缩写”，与小写词所在的词书不同，查词去重不会互相覆盖。
func suppMatches(lower string) []Match {
	var out []Match
	for _, e := range suppEntries {
		if strings.ToLower(e.word) != lower {
			continue
		}
		out = append(out, Match{
			Book:     "常用缩写",
			Word:     e.word,
			IPA:      e.ipa,
			Meaning:  e.meaning,
			Examples: e.examples,
		})
	}
	return out
}
