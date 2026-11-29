package crawler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

type SeedProvider interface {
	NextSeed(ctx context.Context) (string, error)
}

type WikipediaSeedProvider struct {
	httpClient *http.Client
	endpoint   string
	userAgent  string
}

func NewWikipediaSeedProvider(
	httpClient *http.Client,
	endpoint string,
	userAgent string,
) *WikipediaSeedProvider {
	return &WikipediaSeedProvider{
		httpClient: httpClient,
		endpoint:   endpoint,
		userAgent:  userAgent,
	}
}

type wikipediaResponse struct {
	Query struct {
		Pages []struct {
			FullURL string `json:"fullurl"`
		} `json:"pages"`
	} `json:"query"`

	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
}

// Проверяем реализацию интерфейса на этапе компиляции
var _ SeedProvider = (*WikipediaSeedProvider)(nil)

// Возвращает нормализованный URL случайной статьи Википедии
func (p *WikipediaSeedProvider) NextSeed(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(
		ctx,
		5*time.Second,
	)
	defer cancel()
	// Создаём HTTP-запрос.
	params := url.Values{}

	params.Set("action", "query")
	params.Set("generator", "random")
	params.Set("grnnamespace", "0")
	params.Set("grnlimit", "1")
	params.Set("prop", "info")
	params.Set("inprop", "url")
	params.Set("format", "json")
	params.Set("formatversion", "2")

	// Формируем полный URL
	requestURL := p.endpoint + "?" + params.Encode()

	// Создаём HTTP-запрос
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		requestURL,
		nil,
	)

	if err != nil {
		return "", fmt.Errorf("create seed request: %w", err)
	}

	req.Header.Set("User-Agent", p.userAgent)

	// Выполняем запрос.
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("unable to send request: %w", err)
	}
	defer resp.Body.Close()

	// Проверяем http статус
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("got unexpected status code: %d", resp.StatusCode)
	}

	var response wikipediaResponse

	err = json.NewDecoder(resp.Body).Decode(&response)

	if err != nil {
		return "", fmt.Errorf("unable to decode json: %w", err)
	}

	if response.Error != nil {
		return "", fmt.Errorf(
			"Wikipedia API error %s: %s",
			response.Error.Code,
			response.Error.Info,
		)
	}

	if len(response.Query.Pages) == 0 {
		return "", fmt.Errorf("didn't get any random pages")
	}

	rawURL := response.Query.Pages[0].FullURL

	// Разбираем URL
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parse seed URL: %w", err)
	}

	// Проверяем корректность URL
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", fmt.Errorf("invalid seed URL: %q", rawURL)
	}

	return normalizeURL(u), nil
}
