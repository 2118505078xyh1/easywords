package phonetics

import (
	"strings"
	"testing"
)

func TestToIPACommonWords(t *testing.T) {
	cases := []struct {
		phones []string
		want   string
	}{
		// resilient: R IH0 Z IH1 L Y AH0 N T
		{[]string{"R", "IH0", "Z", "IH1", "L", "Y", "AH0", "N", "T"}, "rɪˈzɪljənt"},
		// banana: B AH0 N AE1 N AH0
		{[]string{"B", "AH0", "N", "AE1", "N", "AH0"}, "bəˈnænə"},
		// water: W AO1 T ER0
		{[]string{"W", "AO1", "T", "ER0"}, "ˈwɔtɝ"},
	}
	for _, c := range cases {
		if got := ToIPA(c.phones); got != c.want {
			t.Errorf("ToIPA(%v) = %q, want %q", c.phones, got, c.want)
		}
	}
}

// 主重音只标一次，且标在第一个主重音元音之前。
func TestPrimaryStressOnce(t *testing.T) {
	got := ToIPA([]string{"K", "AE1", "T", "AH0", "G", "AO1", "R", "IY0"})
	if strings.Count(got, "ˈ") != 1 {
		t.Fatalf("stress marks = %q, want exactly one", got)
	}
	// category: K AE1 T AH0 G AO1 R IY0 → 重音落在首个音节首辅音之前。
	if !strings.HasPrefix(got, "ˈk") {
		t.Fatalf("primary stress misplaced: %q", got)
	}
}

// 次重音在主重音尚未出现时标出。
func TestSecondaryStress(t *testing.T) {
	got := ToIPA([]string{"S", "AH0", "B", "W", "EY2", "R"})
	if !strings.Contains(got, "ˌ") {
		t.Fatalf("secondary stress missing: %q", got)
	}
}

func TestParseCMU(t *testing.T) {
	word, phones, ok := ParseCMU("resilient R IH0 Z IH1 L Y AH0 N T")
	if !ok || word != "resilient" || len(phones) != 9 {
		t.Fatalf("parse = %q %v %v", word, phones, ok)
	}
	// 注释与空行
	if _, _, ok := ParseCMU(";;; comment"); ok {
		t.Fatal("comment parsed as word")
	}
	if _, _, ok := ParseCMU("   "); ok {
		t.Fatal("blank parsed as word")
	}
	// 同形异读 word(2) → 词干
	word, _, ok = ParseCMU("read(2) R EH1 D")
	if !ok || word != "read" {
		t.Fatalf("alternate pronunciation = %q", word)
	}
	// 大小写归一
	word, _, _ = ParseCMU("Hello HH AH0 L OW1")
	if word != "hello" {
		t.Fatalf("word not lowercased: %q", word)
	}
}
