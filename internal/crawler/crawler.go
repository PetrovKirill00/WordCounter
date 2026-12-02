package crawler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"
)

type Config struct {
	CrawlerID string
	Token     string

	MaxFrontier int
	MaxSeen     int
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

	for {
		// Проверяем контекст.
		if err := ctx.Err(); err != nil {
			return err
		}

		// Если frontier пуст, получаем новый SeedURL.
		if len(c.frontier) == 0 {
			newSeed, err := c.seedProvider.NextSeed(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}

				log.Printf("get seed URL: %v", err)

				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(seedErrorDelay):
					continue
				}
			}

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

		// Обрабатываем страницу.
		newURLs, err := c.processURL(ctx, curURL)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}

			log.Printf("process URL %q: %v", curURL, err)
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
	// Проверяем правила robots.txt.
	allowed, err := c.robots.Allowed(ctx, rawURL)
	if err != nil {
		return nil, fmt.Errorf("check robots.txt: %w", err)
	}

	if !allowed {
		log.Printf("robots.txt disallows URL %q", rawURL)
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

	// Запрашиваем аренду URL:
	acquireCtx, acquireCancel := context.WithTimeout(
		ctx,
		acquireTimeout,
	)
	response, err := c.grpcClient.AcquireURL(
		acquireCtx,
		&pb.AcquireURLRequest{
			CrawlerId: c.config.CrawlerID,
			Url:       rawURL,
		},
	)

	acquireCancel()

	if err != nil {
		return nil, fmt.Errorf("acquire URL: %w", err)
	}

	log.Printf(
		"AcquireURL %q: %v",
		rawURL,
		response.GetStatus(),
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
	submitCtx, submitCancel := context.WithTimeout(
		ctx,
		submitTimeout,
	)

	_, err = c.grpcClient.SubmitResult(
		submitCtx,
		&pb.SubmitResultRequest{
			CrawlerId:  c.config.CrawlerID,
			Url:        rawURL,
			LeaseId:    leaseID,
			WordCounts: counts,
		},
	)

	submitCancel()

	if err != nil {
		return nil, fmt.Errorf("submit result: %w", err)
	}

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
