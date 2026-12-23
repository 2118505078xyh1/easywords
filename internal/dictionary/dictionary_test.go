package dictionary

import (
	"strings"
	"testing"
)

func TestIPAKnownWords(t *testing.T) {
	for _, w := range []string{"resilient", "banana", "water", "hello"} {
		if got := IPA(w); got == "" {
			t.Errorf("IPA(%q) empty", w)
		}
	}
	if got := IPA("Resilient"); got == "" {
		t.Error("IPA must be case-insensitive")
	}
	if got := IPA("zzzznotaword"); got != "" {
		t.Errorf("IPA(unknown) = %q, want empty", got)
	}
}

// 词形变化应能回退到词干。
func TestIPAInflections(t *testing.T) {
	base := IPA("walk")
	if base == "" {
		t.Fatal("walk missing")
	}
	if IPA("walked") == "" || IPA("walking") == "" {
		t.Error("inflected forms should resolve")
	}
}

func TestBuiltinBooks(t *testing.T) {
	books := Books()
	if len(books) < 3 {
		t.Fatalf("books = %d, want at least 3", len(books))
	}
	for _, b := range books {
		if b.Count() < 100 {
			t.Errorf("book %q has only %d entries", b.Name, b.Count())
		}
		if !b.Builtin {
			t.Errorf("book %q should be builtin", b.Name)
		}
		for _, e := range b.Entries[:5] {
			if e.Word == "" || e.Meaning == "" {
				t.Errorf("book %q has incomplete entry %+v", b.Name, e)
			}
		}
	}
}

// 词书里的词大多应有音标（自带或索引可查）。
func TestBookEntriesHaveIPA(t *testing.T) {
	b, ok := BookByID(Books()[0].ID)
	if !ok {
		t.Fatal("first book missing")
	}
	withIPA := 0
	for _, e := range b.Entries {
		if e.IPA != "" || IPA(e.Word) != "" {
			withIPA++
		}
	}
	ratio := float64(withIPA) / float64(b.Count())
	if ratio < 0.9 {
		t.Fatalf("only %.1f%% of %q entries have IPA", ratio*100, b.Name)
	}
}

// 六级词书里应包含源词表的短语（如 on account of）。
func TestCet6IncludesPhrases(t *testing.T) {
	b, ok := BookByID("cet6")
	if !ok {
		t.Fatal("cet6 book missing")
	}
	hasPhrase := false
	for _, e := range b.Entries {
		if strings.Contains(e.Word, " ") {
			hasPhrase = true
			break
		}
	}
	if !hasPhrase {
		t.Fatal("cet6 book has no phrase entries")
	}
	found := false
	for _, e := range b.Entries {
		if e.Word == "on account of" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("phrase \"on account of\" missing from cet6 book")
	}
}

func TestLookupEnglishWord(t *testing.T) {
	ms := Lookup("Abandon", 5)
	if len(ms) == 0 {
		t.Fatal("abandon not found")
	}
	if !strings.EqualFold(ms[0].Word, "abandon") {
		t.Fatalf("word = %q", ms[0].Word)
	}
	if ms[0].Meaning == "" || ms[0].Book == "" {
		t.Fatalf("incomplete match: %+v", ms[0])
	}
}

func TestLookupPhrase(t *testing.T) {
	if ms := Lookup("on account of", 5); len(ms) == 0 {
		t.Fatal("phrase not found")
	}
}

func TestLookupChineseReverse(t *testing.T) {
	ms := Lookup("放弃", 10)
	if len(ms) == 0 {
		t.Fatal("reverse lookup empty")
	}
	for _, m := range ms {
		if !strings.Contains(m.Meaning, "放弃") {
			t.Fatalf("meaning %q lacks query", m.Meaning)
		}
	}
}

func TestLookupMissing(t *testing.T) {
	if ms := Lookup("zzzznotaword", 5); len(ms) != 0 {
		t.Fatalf("unexpected: %+v", ms)
	}
	if ms := Lookup("   ", 5); len(ms) != 0 {
		t.Fatalf("blank query returned %+v", ms)
	}
}

func TestLookupTag(t *testing.T) {
	ms := Lookup("abandon", 5)
	if len(ms) == 0 {
		t.Fatal("abandon not found")
	}
	if ms[0].Tag != "CET4" {
		t.Fatalf("tag = %q, want CET4", ms[0].Tag)
	}
	// 六级新增词应标 CET6。
	if ms := Lookup("buzz word", 5); len(ms) == 0 || ms[0].Tag != "CET6" {
		t.Fatalf("buzz word tag wrong: %+v", ms)
	}
	// 考研新增词应标 考研。
	if ms := Lookup("according to", 5); len(ms) == 0 || ms[0].Tag != "考研" {
		t.Fatalf("according to tag wrong: %+v", ms)
	}
}

// ExamplesOf 应返回多条例句（最多 3 条）。
func TestExamplesMultiple(t *testing.T) {
	exs := ExamplesOf("abandon")
	if len(exs) < 2 {
		t.Fatalf("examples for abandon = %d, want multiple", len(exs))
	}
	if exs[0].En == "" || exs[0].Zh == "" {
		t.Fatalf("incomplete example: %+v", exs[0])
	}
}

// ThesaurusOf 应返回近义词/反义词。
func TestThesaurus(t *testing.T) {
	th := ThesaurusOf("happy")
	if len(th.Synonyms) == 0 {
		t.Fatal("happy should have synonyms")
	}
	if len(th.Antonyms) == 0 {
		t.Fatal("happy should have antonyms")
	}
}

// SimilarOf 应返回音素编辑距离 1 的相似词。
func TestSimilar(t *testing.T) {
	sim := SimilarOf("light")
	if len(sim) == 0 {
		t.Fatal("light should have similar-sounding words")
	}
}

// FormsOf 应返回屈折与派生词形。
func TestForms(t *testing.T) {
	forms := FormsOf("abandon")
	if len(forms) == 0 {
		t.Fatal("abandon should have forms")
	}
	found := false
	for _, f := range forms {
		if f == "abandoned" {
			found = true
		}
	}
	if !found {
		t.Fatalf("forms of abandon missing 'abandoned': %v", forms)
	}
}

// 查词结果应带近反义词、近音词与词形变化。
func TestLookupRichFields(t *testing.T) {
	ms := Lookup("happy", 5)
	if len(ms) == 0 {
		t.Fatal("happy not found")
	}
	m := ms[0]
	if len(m.Examples) == 0 || len(m.Thesaurus.Synonyms) == 0 || len(m.Thesaurus.Antonyms) == 0 {
		t.Fatalf("rich fields missing: %+v", m)
	}
}

// 相关词应能查到中文释义（含所有格与词形回退）。
func TestRelatedMeaning(t *testing.T) {
	cases := map[string]string{
		"glad":        "高兴",
		"abandons":    "放弃",
		"abandoned":   "抛弃",
		"parent's":    "父母",
		"unhappiness": "苦恼",
	}
	for w, want := range cases {
		got := RelatedMeaning(w)
		if !strings.Contains(got, want) {
			t.Errorf("RelatedMeaning(%q) = %q, want contains %q", w, got, want)
		}
	}
}

// 所有内置词书的词条（含短语）都应至少有 3 个带中文翻译的例句。
func TestAllBookEntriesHaveThreeExamples(t *testing.T) {
	for _, b := range Books() {
		for _, e := range b.Entries {
			exs := ExamplesOf(e.Word)
			if len(exs) < 3 {
				t.Fatalf("%s %q has %d examples, want at least 3", b.ID, e.Word, len(exs))
			}
			for i, ex := range exs[:3] {
				if strings.TrimSpace(ex.En) == "" || strings.TrimSpace(ex.Zh) == "" {
					t.Fatalf("%s %q example %d incomplete: %+v", b.ID, e.Word, i, ex)
				}
			}
		}
	}
}
