package crawler

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
)

// FetchedPage содержит фактический URL
// скачанной страницы и её содержимое.
type FetchedPage struct {
	URL  string
	Body []byte
}

// fetchURL скачивает страницу по HTTP/HTTPS.
func (c *Crawler) fetchURL(
	ctx context.Context,
	rawURL string,
) (FetchedPage, error) {
	// Ограничиваем время выполнения запроса.
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	// Создаём HTTP-запрос.
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		rawURL,
		nil,
	)
	if err != nil {
		return FetchedPage{}, fmt.Errorf(
			"create HTTP request: %w", err,
		)
	}

	// Выполняем запрос.
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return FetchedPage{}, fmt.Errorf(
			"execute HTTP request: %w", err,
		)
	}
	defer resp.Body.Close()

	// Проверяем HTTP-статус.
	if resp.StatusCode != http.StatusOK {
		return FetchedPage{}, fmt.Errorf(
			"unexpected HTTP status: %d",
			resp.StatusCode,
		)
	}

	// Проверяем тип содержимого.
	contentType := resp.Header.Get("Content-Type")

	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return FetchedPage{}, fmt.Errorf(
			"parse Content-Type %q: %w",
			contentType,
			err,
		)
	}

	if mediaType != "text/html" {
		return FetchedPage{}, fmt.Errorf(
			"unsupported Content-Type: %q",
			mediaType,
		)
	}

	// Читаем содержимое с ограничением размера.
	body, err := io.ReadAll(
		io.LimitReader(resp.Body, maxPageSize+1),
	)
	if err != nil {
		return FetchedPage{}, fmt.Errorf(
			"read response body: %w", err,
		)
	}

	// Проверяем, не превышен ли допустимый размер.
	if len(body) > maxPageSize {
		return FetchedPage{}, fmt.Errorf(
			"page exceeds maximum size of %d bytes",
			maxPageSize,
		)
	}

	// Возвращаем фактический URL и содержимое страницы.
	return FetchedPage{
		URL:  resp.Request.URL.String(),
		Body: body,
	}, nil
}
