// Package dictionary 提供单词音标查询与内置词书目录。
//
// 音标来自 CMU 发音词典（经 ARPAbet→IPA 转换，见 internal/phonetics），
// 编译进二进制，完全离线可用。词书是"一批单词 + 释义"的清单；内置几本
// 常用词书，用户也可以导入自己的。
package dictionary

import "strings"

// IPA 返回单词的音标（不含斜杠）。找不到时返回空串。
// 查询大小写不敏感，并尝试去掉常见词尾变化（复数、过去式）。
func IPA(word string) string {
	w := strings.ToLower(strings.TrimSpace(word))
	if w == "" {
		return ""
	}
	if ipa, ok := ipaIndex[w]; ok {
		return ipa
	}
	// 词形变化回退：-s / -es / -ed / -ing / -ly。
	for _, suffix := range []string{"s", "es", "ed", "d", "ing", "ly"} {
		if base, ok := strings.CutSuffix(w, suffix); ok && base != "" {
			if ipa, ok := ipaIndex[base]; ok {
				return ipa
			}
			// 双写辅音（stopped → stop）
			if n := len(base); n > 1 && base[n-1] == base[n-2] {
				if ipa, ok := ipaIndex[base[:n-1]]; ok {
					return ipa
				}
			}
		}
	}
	// -e 结尾加 ing/ed 的情形（making → make）
	if ipa, ok := ipaIndex[w+"e"]; ok {
		return ipa
	}
	return ""
}

// Book 是一本词书。
type Book struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Builtin 表示随应用内置，不可删除。
	Builtin bool `json:"builtin"`
	// Entries 是词条：单词、释义、可选例句。
	Entries []Entry `json:"entries"`
}

// Entry 是一个词条。
type Entry struct {
	Word string `json:"word"`
	// IPA 是音标（不含斜杠）。词书自带时优先用它；为空则查内置音标索引。
	IPA     string `json:"ipa,omitempty"`
	Meaning string `json:"meaning"`
	Example string `json:"example,omitempty"`
	// Tags 标注这个词还属于哪些考试词表，如「四级」「六级」「考研」。
	Tags []string `json:"tags,omitempty"`
}

// Count 返回词条数。
func (b Book) Count() int { return len(b.Entries) }

// Books 返回内置词书。
func Books() []Book { return builtinBooks }

// BookByID 按 ID 查找词书。
func BookByID(id string) (Book, bool) {
	for _, b := range builtinBooks {
		if b.ID == id {
			return b, true
		}
	}
	return Book{}, false
}
