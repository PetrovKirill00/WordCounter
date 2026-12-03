package crawler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"
)

type Config struct {
	CrawlerID string
	Token     string

	MaxFrontier int
	MaxSeen     int
	MaxPages    int
}

type RobotsChecker interface {
	Allowed(ctx context.Context, rawURL string) (bool, error)
}

type Crawler struct {
	config Config

	// Стек, который при переполнении MaxFrontier
	// выбрасывает старые записи
	frontier []string
	seen     map[string]struct{}

	// Клиент центрального gRPC-сервера
	grpcClient pb.WordCountServiceClient

	// Клиент для скачивания веб-страниц
	httpClient *http.Client

	seedProvider SeedProvider

	robots RobotsChecker
}

type URLWaiter interface {
	WaitForURL(ctx context.Context, rawURL string) error
}

func New(
	config Config,
	grpcClient pb.WordCountServiceClient,
	httpClient *http.Client,
	seedProvider SeedProvider,
	robots RobotsChecker,
) *Crawler {
	return &Crawler{
		config:       config,
		frontier:     make([]string, 0),
		seen:         make(map[string]struct{}),
		grpcClient:   grpcClient,
		httpClient:   httpClient,
		seedProvider: seedProvider,
		robots:       robots,
	}
}

// Run запускает непрерывный обход графа веб-страниц.
// При опустошении frontier получает новый URL
// через SeedProvider.
// Завершает работу при отмене контекста.
func (c *Crawler) Run(ctx context.Context) error {
	// Проверяем конфигурацию.
	if c.config.CrawlerID == "" {
		return errors.New("crawler ID is empty")
	}
	if c.config.MaxFrontier <= 0 {
		return errors.New("MaxFrontier must be positive")
	}
	if c.config.MaxSeen <= 0 {
		return errors.New("MaxSeen must be positive")
	}

	// Проверяем зависимости.
	if c.grpcClient == nil {
		return errors.New("gRPC client is nil")
	}
	if c.httpClient == nil {
		return errors.New("HTTP client is nil")
	}
	if c.seedProvider == nil {
		return errors.New("seed provider is nil")
	}
	if c.robots == nil {
		return errors.New("robots checker is nil")
	}
	if c.config.MaxPages < 0 {
		return errors.New("MaxPages must not be negative")
	}

	processedPages := 0
	for {
		// Проверяем контекст.
		if err := ctx.Err(); err != nil {
			return err
		}

		// Проверяем ограничение количества страниц.
		if c.config.MaxPages > 0 &&
			processedPages >= c.config.MaxPages {

			slog.Info(
				"page limit reached",
				"attempted_pages", processedPages,
			)

			return nil
		}

		// Если frontier пуст, получаем новый SeedURL.
		if len(c.frontier) == 0 {
			newSeed, err := c.seedProvider.NextSeed(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}

				slog.Warn(
					"seed request failed",
					"error", err,
					"retry_in", seedErrorDelay,
				)

				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(seedErrorDelay):
					continue
				}
			}

			slog.Info(
				"seed URL received",
				"url", newSeed,
			)
			c.enqueue(newSeed)

			// SeedURL мог уже присутствовать в seen.
			if len(c.frontier) == 0 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(duplicateSeedDelay):
					continue
				}
			}
		}

		// Извлекаем самый свежий URL.
		curURL, ok := c.popNewest()
		if !ok {
			continue
		}

		processedPages++

		// Обрабатываем страницу.
		newURLs, err := c.processURL(ctx, curURL)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}

			slog.Warn(
				"page processing failed",
				"url", curURL,
				"error", err,
			)
			continue
		}

		// Добавляем обнаруженные ссылки во frontier.
		for _, nextURL := range newURLs {
			c.enqueue(nextURL)
		}
	}
}

// processURL обрабатывает одну страницу и
// возвращает обнаруженные на ней ссылки
// rawURL должен быть предваритально нормализован
func (c *Crawler) processURL(
	ctx context.Context,
	rawURL string,
) ([]string, error) {
	start := time.Now()
	// Проверяем правила robots.txt.
	allowed, err := c.robots.Allowed(ctx, rawURL)
	if err != nil {
		return nil, fmt.Errorf("check robots.txt: %w", err)
	}

	if !allowed {
		slog.Debug(
			"URL disallowed by robots.txt",
			"url", rawURL,
		)
		return nil, nil
	}

	// Ожидаем разрешения сайта до получения аренды.
	if waiter, ok := c.httpClient.Transport.(URLWaiter); ok {
		if err := waiter.WaitForURL(ctx, rawURL); err != nil {
			return nil, fmt.Errorf(
				"wait before acquire URL: %w", err,
			)
		}
	}

	// Запрашиваем аренду URL с повторными попытками.
	response, err := c.acquireURLWithRetry(ctx, rawURL)
	if err != nil {
		return nil, err
	}

	slog.Debug(
		"AcquireURL response",
		"url", rawURL,
		"status", response.GetStatus().String(),
	)
	// Проверяем результат получения аренды
	switch response.GetStatus() {
	case pb.AcquireURLStatus_ACQUIRE_URL_STATUS_BUSY:
		return nil, nil
	case pb.AcquireURLStatus_ACQUIRE_URL_STATUS_COMPLETED:
		return nil, nil
	case pb.AcquireURLStatus_ACQUIRE_URL_STATUS_ACQUIRED:
		// Ничего. Продолжнаем обработку
	default:
		return nil, fmt.Errorf(
			"unknown acquire status: %v",
			response.GetStatus(),
		)
	}

	leaseID := response.GetLeaseId()

	if leaseID == "" {
		return nil, fmt.Errorf("server returned empty lease ID")
	}

	// Скачиваем страницу
	page, err := c.fetchURL(ctx, rawURL)
	if err != nil {
		return nil, fmt.Errorf("fetch URL: %w", err)
	}

	// Извлекаем текст
	text, err := extractText(page.Body)
	if err != nil {
		return nil, fmt.Errorf("extract text: %w", err)
	}

	// Посчитываем слова
	counts := countWords(text)

	// Извлекаем ссылки относительно фактического URL.
	links, err := extractLinks(page.URL, page.Body)
	if err != nil {
		return nil, fmt.Errorf("extract links: %w", err)
	}

	// Отправляем результаты на сервер
	// с повторными попытками.
	err = c.submitResultWithRetry(
		ctx,
		&pb.SubmitResultRequest{
			CrawlerId:  c.config.CrawlerID,
			Url:        rawURL,
			LeaseId:    leaseID,
			WordCounts: counts,
		},
	)

	if err != nil {
		return nil, err
	}

	var totalWords int64

	for _, count := range counts {
		totalWords += count
	}

	slog.Info(
		"page processed",
		"url", rawURL,
		"words", totalWords,
		"unique_words", len(counts),
		"links", len(links),
		"duration", time.Since(start).Round(time.Millisecond),
	)

	return links, nil
}

// enqueue добавляет новый URL в конец очереди
func (c *Crawler) enqueue(url string) {
	// Проверить, есть ли URL в seen.
	if _, ok := c.seen[url]; ok {
		return
	}
	if len(c.seen) >= c.config.MaxSeen {
		// Если seen переполнен — очистить его.
		slog.Debug(
			"seen reset",
			"size", len(c.seen),
		)
		clear(c.seen)
	}
	// 4. Добавить URL в seen.
	c.seen[url] = struct{}{}
	// 5. Добавить URL в конец frontier.
	c.frontier = append(c.frontier, url)
	// 6. Если frontier превышает MaxFrontier:
	//    удалить самый старый URL из начала.
	if len(c.frontier) > c.config.MaxFrontier {
		c.frontier = c.frontier[1:]
	}
}

// popNewest извлекает самый новый URL.
// bool показывает, удалось ли извлечь элемент.
func (c *Crawler) popNewest() (string, bool) {
	if len(c.frontier) == 0 {
		return "", false
	}
	// Получить последний элемент.
	last := c.frontier[len(c.frontier)-1]
	// Удалить его из frontier.
	c.frontier = c.frontier[:len(c.frontier)-1]

	return last, true
}
