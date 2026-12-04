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

	MaxFrontier      int
	MaxURLsPerOrigin int // 0 uses the default
	MaxSeen          int
	MaxPages         int
}

type RobotsChecker interface {
	Allowed(ctx context.Context, rawURL string) (bool, error)
}

type Crawler struct {
	config Config

	// FIFO-очереди по origin с циклическим выбором.
	frontier *Frontier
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

type OriginBlockChecker interface {
	IsOriginBlocked(rawURL string) bool
}

// OriginStateReader предоставляет планировщику состояние origin без I/O.
type OriginStateReader interface {
	OriginAvailability(origin string) (wait time.Duration, blocked bool)
}

type RequestBudgetWaiter interface {
	WaitForRequestBudget(ctx context.Context) error
}

func New(
	config Config,
	grpcClient pb.WordCountServiceClient,
	httpClient *http.Client,
	seedProvider SeedProvider,
	robots RobotsChecker,
) *Crawler {
	if config.MaxURLsPerOrigin == 0 {
		config.MaxURLsPerOrigin = defaultMaxURLsPerOrigin
	}
	return &Crawler{
		config:       config,
		frontier:     newFrontier(config.MaxFrontier, config.MaxURLsPerOrigin),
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
	if c.config.MaxURLsPerOrigin <= 0 {
		return errors.New("MaxURLsPerOrigin must be positive")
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

		// Проверяем, возможны ли ещё HTTP-запросы
		// до окончания общего времени обхода.
		if waiter, ok := c.httpClient.Transport.(RequestBudgetWaiter); ok {
			if err := waiter.WaitForRequestBudget(ctx); err != nil {
				return err
			}
		}

		// Если frontier пуст, получаем новый SeedURL.
		if c.frontier.Len() == 0 {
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
			if c.frontier.Len() == 0 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(duplicateSeedDelay):
					continue
				}
			}
		}

		// Выбираем готовый origin; отложенные URL не извлекаем.
		curURL, ok, wait := c.frontier.PopReady(c.originAvailability)
		if !ok {
			if wait > 0 {
				slog.Debug("all origins deferred", "wait", wait.Round(time.Millisecond))
				timer := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					timer.Stop()
					return ctx.Err()
				case <-timer.C:
				}
			}
			// Если все очереди были заблокированы, на следующей
			// итерации получим новый seed. Иначе повторим выбор origin.
			continue
		}

		processedPages++

		// Обрабатываем страницу.
		newURLs, err := c.processURL(ctx, curURL)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}

			// Ожидаемые пропуски страниц.
			if errors.Is(err, errSiteWaitTooLong) ||
				errors.Is(err, errCachedRobotsLoad) {

				slog.Debug(
					"page skipped",
					"url", curURL,
					"error", err,
				)

				continue
			}

			// Остальные ошибки обработки страницы.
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

	if checker, ok := c.httpClient.Transport.(OriginBlockChecker); ok {
		if checker.IsOriginBlocked(rawURL) {
			slog.Debug(
				"URL skipped: origin blocked",
				"url", rawURL,
			)

			return nil, nil
		}
	}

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

// enqueue добавляет URL, если он ещё не был обнаружен и есть место.
// Отклонённые frontier ссылки не попадают в seen.
func (c *Crawler) enqueue(rawURL string) {
	// Не занимаем frontier ссылками на уже заблокированный origin.
	if c.httpClient != nil {
		if checker, ok := c.httpClient.Transport.(OriginBlockChecker); ok && checker.IsOriginBlocked(rawURL) {
			return
		}
	}
	if _, ok := c.seen[rawURL]; ok {
		return
	}
	if !c.frontier.Push(rawURL) {
		return
	}
	if len(c.seen) >= c.config.MaxSeen {
		slog.Debug("seen reset", "size", len(c.seen))
		clear(c.seen)
	}
	c.seen[rawURL] = struct{}{}
}

// originAvailability объединяет независимые ограничения транспорта
// и кеша robots.txt. Состояние хранится в них, а не во Frontier.
func (c *Crawler) originAvailability(origin string) (time.Duration, bool) {
	var wait time.Duration
	if checker, ok := c.httpClient.Transport.(OriginStateReader); ok {
		delay, blocked := checker.OriginAvailability(origin)
		if blocked {
			return 0, true
		}
		wait = delay
	} else if checker, ok := c.httpClient.Transport.(OriginBlockChecker); ok && checker.IsOriginBlocked(origin) {
		return 0, true
	}
	if checker, ok := c.robots.(OriginStateReader); ok {
		delay, blocked := checker.OriginAvailability(origin)
		if blocked {
			return 0, true
		}
		wait = max(wait, delay)
	}
	return wait, false
}
