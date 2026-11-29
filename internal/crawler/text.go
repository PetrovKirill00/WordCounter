package crawler

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

func countWords(text string) map[string]int64 {
	counts := make(map[string]int64)

	words := strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})

	for _, word := range words {
		word = strings.ToLower(word)

		counts[word]++
	}

	return counts
}

func extractText(body []byte) (string, error) {
	// Превращаем body []byte в io.Reader
	reader := bytes.NewReader(body)

	// Разбираем HTML в дерево узлов
	doc, err := html.Parse(reader)
	if err != nil {
		return "", fmt.Errorf("parse HTML: %w", err)
	}

	var parts []string

	var walk func(n *html.Node, insideBody bool)

	walk = func(n *html.Node, insideBody bool) {
		// Проверяем HTML-элементы
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "noscript", "template", "svg":
				return
			case "body":
				insideBody = true
			}
		}

		// Собираем текст внутри body
		if insideBody && n.Type == html.TextNode {
			text := strings.TrimSpace(n.Data)
			if text != "" {
				parts = append(parts, text)
			}
		}

		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, insideBody)
		}
	}

	walk(doc, false)

	return strings.Join(parts, " "), nil
}
