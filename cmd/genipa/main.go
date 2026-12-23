package main

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strings"

	"example.com/easywords/internal/phonetics"
)

func main() {
	// 只保留单词表里出现的词，避免把 13 万条全塞进二进制。
	wanted := map[string]bool{}
	if len(os.Args) > 1 {
		f, err := os.Open(os.Args[1])
		if err == nil {
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 1<<20), 1<<20)
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				word := strings.Fields(line)[0]
				word = strings.ToLower(strings.Trim(word, "[](),.;:0123456789"))
				if word != "" {
					wanted[word] = true
				}
			}
			f.Close()
		}
	}
	cmu, err := os.Open(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer cmu.Close()

	out := map[string]string{}
	sc := bufio.NewScanner(cmu)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		word, phones, ok := phonetics.ParseCMU(sc.Text())
		if !ok {
			continue
		}
		if len(wanted) > 0 && !wanted[word] {
			continue
		}
		if _, seen := out[word]; seen {
			continue // 同形异读只取第一种
		}
		ipa := phonetics.ToIPA(phones)
		if ipa != "" {
			out[word] = ipa
		}
	}
	keys := make([]string, 0, len(out))
	for k := range out {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Println("// Code generated from CMUdict (BSD-style, Carnegie Mellon University). DO NOT EDIT.")
	fmt.Println("// 只收录内置词书用到的词，减小二进制体积。")
	fmt.Println()
	fmt.Println("package dictionary")
	fmt.Println()
	fmt.Printf("// ipaIndex 是单词到 IPA 音标的映射（共 %d 条）。\n", len(keys))
	fmt.Println("var ipaIndex = map[string]string{")
	for _, k := range keys {
		fmt.Printf("\t%q: %q,\n", k, out[k])
	}
	fmt.Println("}")
}
