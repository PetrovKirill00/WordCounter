package crawler

import (
	"bytes"
	"fmt"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// extractBaseURL возвращает базовый URL HTML-документа.
// Если элемент <base> с href отсутствует или содержит
// неподходящий адрес, возвращает исходный pageURL.
func extractBaseURL(
	doc *html.Node,
	pageURL *url.URL,
) *url.URL {
	var walk func(*html.Node) *url.URL

	walk = func(n *html.Node) *url.URL {
		if n.Type == html.ElementNode && n.Data == "base" {
			for _, attr := range n.Attr {
				if attr.Key != "href" {
					continue
				}

				href := strings.TrimSpace(attr.Val)

				ref, err := url.Parse(href)
				if err != nil {
					return pageURL
				}

				absolute := pageURL.ResolveReference(ref)

				if absolute.Scheme != "http" && absolute.Scheme != "https" {
					return pageURL
				}

				if absolute.Hostname() == "" {
					return pageURL
				}

				return absolute
			}
		}

		// Рекурсивно обходим дочерние узлы.
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			result := walk(child)

			if result != nil {
				return result
			}
		}

		return nil
	}

	result := walk(doc)

	if result == nil {
		return pageURL
	}

	return result
}

// extractLinks извлекает уникальные абсолютные
// HTTP/HTTPS URL из HTML-страницы
// extractLinks извлекает уникальные нормализованные
// абсолютные HTTP/HTTPS URL из HTML-страницы.
// Ссылки на саму страницу исключаются из результата.
func extractLinks(
	pageURL string,
	body []byte,
) ([]string, error) {
	// Разбираем фактический URL текущей страницы.
	page, err := url.Parse(pageURL)
	if err != nil {
		return nil, err
	}

	if (page.Scheme != "http" && page.Scheme != "https") ||
		page.Hostname() == "" {
		return nil, fmt.Errorf("invalid page URL: %q", pageURL)
	}

	// Строим дерево HTML.
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	// Определяем базовый адрес документа.
	base := extractBaseURL(doc, page)

	// Нормализуем адрес текущей страницы.
	normalizedPage := normalizeURL(page)

	// Создаём структуры для хранения результата.
	links := make([]string, 0)
	seen := make(map[string]struct{})

	// Объявляем рекурсивную функцию обхода.
	var walk func(*html.Node)

	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "a" {
			for _, attr := range n.Attr {
				if attr.Key != "href" {
					continue
				}

				href := strings.TrimSpace(attr.Val)

				// Разбираем найденную ссылку.
				ref, err := url.Parse(href)
				if err != nil {
					continue
				}

				// Преобразуем ссылку в абсолютный URL.
				absolute := base.ResolveReference(ref)

				// Оставляем только HTTP/HTTPS.
				if absolute.Scheme != "http" &&
					absolute.Scheme != "https" {
					continue
				}

				// Проверяем наличие имени хоста.
				if absolute.Hostname() == "" {
					continue
				}

				// Нормализуем найденный URL.
				sref := normalizeURL(absolute)

				// Пропускаем ссылки на текущую страницу.
				if sref == normalizedPage {
					continue
				}

				// Пропускаем дубликаты.
				if _, ok := seen[sref]; ok {
					continue
				}

				// Сохраняем новую ссылку.
				seen[sref] = struct{}{}
				links = append(links, sref)
			}
		}

		// Рекурсивно обходим дочерние узлы.
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}

	walk(doc)

	return links, nil
}
