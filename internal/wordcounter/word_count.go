package wordcounter

import (
	"fmt"
	"io"
	"strings"
	"unicode"
)

type WordCount struct {
	Word  string `json:"word"`
	Count int64  `json:"count"`
}

func NormalizeWord(word string) string {
	word = strings.TrimFunc(word, unicode.IsPunct)
	return strings.ToLower(word)
}

func CountWords(r io.Reader) (map[string]int64, error) {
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

		word = NormalizeWord(word)
		if word == "" {
			continue
		}
		counts[word]++
	}

	return counts, nil
}

func MapToWordCount(counts map[string]int64) []WordCount {
	res := make([]WordCount, 0, len(counts))
	for word, count := range counts {
		res = append(res, WordCount{
			Word:  word,
			Count: count,
		})
	}
	return res
}

func WriteWordCounts(pairs []WordCount, w io.Writer) error {
	for _, pair := range pairs {
		_, err := fmt.Fprintf(w, "%s: %d\n", pair.Word, pair.Count)
		if err != nil {
			return err
		}
	}
	return nil
}
