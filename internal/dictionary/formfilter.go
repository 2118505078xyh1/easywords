package dictionary

import "strings"

// derivPrefixes 是常见的英语派生前缀。form == 前缀 + 原词 时视为真实派生
// （unhappy、rewrite、overact…）。
var derivPrefixes = []string{
	"un", "in", "im", "il", "ir", "dis", "non", "mis",
	"pre", "post", "over", "under", "re", "out", "super",
	"anti", "sub", "fore", "inter", "co", "de",
}

// derivedStems 返回 base 在派生时可保留的词干（含去尾 e、y→i）。
func derivedStems(base string) []string {
	b := strings.ToLower(strings.TrimSpace(base))
	out := []string{b}
	if strings.HasSuffix(b, "e") && len(b) > 1 {
		out = append(out, b[:len(b)-1])
	}
	if strings.HasSuffix(b, "y") && len(b) > 1 {
		out = append(out, b[:len(b)-1]+"i")
	}
	return out
}

// inflectedForms 返回 base 的规则屈折/副词形式集合（复数、过去式、进行时、-ly）。
func inflectedForms(base string) map[string]bool {
	b := strings.ToLower(strings.TrimSpace(base))
	out := map[string]bool{}
	add := func(s string) { out[s] = true }
	n := len(b)
	if n == 0 {
		return out
	}
	vowel := func(c byte) bool { return strings.ContainsRune("aeiou", rune(c)) }
	add(b)
	add(b + "s")
	add(b + "ed")
	add(b + "ing")
	add(b + "ly")
	last := b[n-1]
	// -es 只用于咝音/ o 结尾（boxes, goes），避免 ban→banes 这类误配。
	if n >= 2 && (strings.HasSuffix(b, "s") || strings.HasSuffix(b, "x") || strings.HasSuffix(b, "z") ||
		strings.HasSuffix(b, "ch") || strings.HasSuffix(b, "sh") || strings.HasSuffix(b, "o")) {
		add(b + "es")
	}
	// 不发音的 e 才能省略（make→making）；ee/oe/ye 结尾不省（see→seeing, bee→bees）。
	if last == 'e' && n >= 2 && !vowel(b[n-2]) {
		st := b[:n-1]
		add(st + "ing")
		add(st + "ed")
		add(st + "d")
	}
	if last == 'y' && n >= 2 && !vowel(b[n-2]) {
		st := b[:n-1]
		add(st + "ies")
		add(st + "ied")
	}
	if n >= 2 && !vowel(last) && vowel(b[n-2]) && last != b[n-2] {
		c := string(last)
		add(b + c + "ing")
		add(b + c + "ed")
	}
	return out
}

// plausibleForm 判断 f 是否是 base 的合理词形：
//   - 规则屈折/副词（复数、过去式、进行时、-ly）；
//   - 或 base 至少 4 个字母时，以词干开头的派生词（abandonment、happiness）。
//
// 后者只对长词放行：短词若只按“包含子串”放行，会把 band/beer/read 这类
// 只是共享前缀的别的词误当成词形变化（历史上就是这样污染的）。
func plausibleForm(base, f string) bool {
	b := strings.ToLower(strings.TrimSpace(base))
	fl := strings.ToLower(strings.TrimSpace(f))
	if fl == "" || fl == b {
		return false
	}
	if inflectedForms(b)[fl] {
		return true
	}
	// 常见前缀派生：unhappy、rewrite、overact、dislike……
	for _, p := range derivPrefixes {
		if fl == p+b {
			return true
		}
	}
	if len([]rune(b)) >= 4 {
		for _, s := range derivedStems(b) {
			if s != "" && strings.HasPrefix(fl, s) {
				return true
			}
		}
	}
	return false
}
