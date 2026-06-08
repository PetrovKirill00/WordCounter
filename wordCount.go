package main

import (
	"fmt"
	"io"
	"strings"
	"unicode"
)

type wordCount struct {
	Word  string `json:"word"`
	Count int64  `json:"count"`
}

func normalizeWord(word string) string {
	word = strings.TrimFunc(word, unicode.IsPunct)
	return strings.ToLower(word)
}

func countWords(r io.Reader) (map[string]int64, error) {
	counts := make(map[string]int64)

	var word string
	for {
		_, err := fmt.Fscan(r, &word)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}

		word = normalizeWord(word)
		if word == "" {
			continue
		}
		counts[word]++
	}
	return counts, nil
}

func mapToWordCount(counts map[string]int64) []wordCount {
	res := make([]wordCount, 0, len(counts))
	for word, count := range counts {
		res = append(res, wordCount{
			Word:  word,
			Count: count,
		})
	}
	return res
}

func writeWordCounts(pairs []wordCount, w io.Writer) error {
	for _, pair := range pairs {
		_, err := fmt.Fprintf(w, "%s: %d\n", pair.Word, pair.Count)
		if err != nil {
			return err
		}
	}
	return nil
}
