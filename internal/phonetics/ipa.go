// Package phonetics 把 CMU 发音词典的 ARPAbet 音素转成 IPA 音标。
//
// CMUdict 用 ARPAbet（AA1, K, S 之类），用户看得懂的是 IPA（/ˈbænən/）。
// 这里做一张对照表加"哪些音素是重音、哪个元音带主重音"的处理，输出
// 一个接近常见英式/美式词典写法的 IPA 串。它不追求与任何一家词典逐字
// 一致，只求读音可辨认、重音位置正确。
package phonetics

import (
	"strconv"
	"strings"
)

// arpabet 是 ARPAbet 元音与辅音到 IPA 的对照。
// 元音按美式常见读法；同一音素在词典里有多种写法时取最常见的一种。
var arpabet = map[string]string{
	// 单元音
	"AA": "ɑ", "AE": "æ", "AH": "ʌ", "AO": "ɔ", "EH": "ɛ", "ER": "ɝ",
	"IH": "ɪ", "IY": "i", "UH": "ʊ", "UW": "u",
	// 双元音
	"AY": "aɪ", "AW": "aʊ", "EY": "eɪ", "OW": "oʊ", "OY": "ɔɪ",
	// 辅音
	"B": "b", "CH": "tʃ", "D": "d", "DH": "ð", "F": "f", "G": "g",
	"HH": "h", "JH": "dʒ", "K": "k", "L": "l", "M": "m", "N": "n",
	"NG": "ŋ", "P": "p", "R": "r", "S": "s", "SH": "ʃ", "T": "t",
	"TH": "θ", "V": "v", "W": "w", "Y": "j", "Z": "z", "ZH": "ʒ",
}

// vowel 报告某音素（去掉数字后）是否为元音。
func vowel(p string) bool {
	switch p {
	case "AA", "AE", "AH", "AO", "EH", "ER", "IH", "IY", "UH", "UW",
		"AY", "AW", "EY", "OW", "OY":
		return true
	}
	return false
}

// stress 返回音素的重音标记：1 主重音、2 次重音、0 无。
func stress(p string) int {
	if n := len(p); n > 0 {
		if d := p[n-1]; d >= '0' && d <= '2' {
			return int(d - '0')
		}
	}
	return 0
}

// strip 去掉音素末尾的重音数字。
func strip(p string) string {
	for len(p) > 0 {
		last := p[len(p)-1]
		if last >= '0' && last <= '2' {
			p = p[:len(p)-1]
			continue
		}
		break
	}
	return p
}

// ToIPA 把一串 ARPAbet 音素（如 ["R","IH0","Z","IH1","L","Y","AH0","N","T"]）
// 转成带重音符号的 IPA 串（如 ˈrɪzɪljənt），不含首尾斜杠。
func ToIPA(phones []string) string {
	// 先把音素转成 IPA 片段，并记住每个元音的位置与重音级别。
	type piece struct {
		ipa     string
		isVowel bool
		stress  int
	}
	var pieces []piece
	for _, raw := range phones {
		if raw == "" {
			continue
		}
		base := strip(raw)
		ipa, ok := arpabet[base]
		if !ok {
			continue
		}
		v := vowel(base)
		if v && stress(raw) == 0 {
			// 非重读短元音弱化为 ə。
			switch base {
			case "AH", "AE", "EH":
				ipa = "ə"
			}
		}
		pieces = append(pieces, piece{ipa: ipa, isVowel: v, stress: stress(raw)})
	}

	// 重音符号标在"该元音所属音节的起始处"：向前跨过紧邻的辅音串。
	marks := make(map[int]string) // 下标 -> 前缀符号
	for i, p := range pieces {
		if !p.isVowel || p.stress == 0 {
			continue
		}
		mark := ""
		switch p.stress {
		case 1:
			if !hasMark(marks, "ˈ") {
				mark = "ˈ"
			}
		case 2:
			if !hasMark(marks, "ˈ") && !hasMark(marks, "ˌ") {
				mark = "ˌ"
			}
		}
		if mark == "" {
			continue
		}
		// 向前跨过辅音串（但不越过前一个元音）。
		j := i
		for j > 0 && !pieces[j-1].isVowel {
			j--
		}
		marks[j] = mark
	}

	var b strings.Builder
	for i, p := range pieces {
		b.WriteString(marks[i])
		b.WriteString(p.ipa)
	}
	return b.String()
}

// piece 是一个已转成 IPA 的音素片段。
type piece struct {
	ipa     string
	isVowel bool
	stress  int
}

// hasMark 报告已放置的重音符号里是否含有 mark。
func hasMark(marks map[int]string, mark string) bool {
	for _, m := range marks {
		if m == mark {
			return true
		}
	}
	return false
}

// ParseCMU 把 CMUdict 的一行（"word R IH0 Z IH1 L Y AH0 N T"）解析为
// 单词与音素列表。注释行、空行返回 ok=false。
func ParseCMU(line string) (word string, phones []string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, ";;;") {
		return "", nil, false
	}
	// 去掉行尾可能的 "#" 注释。
	if i := strings.Index(line, "#"); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return "", nil, false
	}
	word = fields[0]
	// CMUdict 用 word(2) 标注同形异读，取第一种（首个不带括号的）即可。
	if i := strings.IndexByte(word, '('); i > 0 {
		if n, err := strconv.Atoi(strings.Trim(word[i+1:], ")")); err == nil && n > 1 {
			// 保留，调用方按词去重时自然会保留第一次出现。
			_ = n
		}
		word = word[:i]
	}
	return strings.ToLower(word), fields[1:], true
}
