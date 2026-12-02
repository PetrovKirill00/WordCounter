package crawler

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/temoto/robotstxt"
)

type RobotsEntry struct {
	group     *robotstxt.Group
	expiresAt time.Time
	loadErr   error
}

type RobotsCache struct {
	httpClient *http.Client
	userAgent  string
	entries    map[string]RobotsEntry

	onCrawlDelay func(string, time.Duration) error
}

func NewRobotsCache(
	httpClient *http.Client,
	userAgent string,
) *RobotsCache {
	return &RobotsCache{
		httpClient: httpClient,
		userAgent:  userAgent,
		entries:    make(map[string]RobotsEntry),
	}
}

// SetCrawlDelayHandler устанавливает функцию,
// вызываемую при успешном обновлении правил сайта.
func (r *RobotsCache) SetCrawlDelayHandler(
	handler func(string, time.Duration) error,
) {
	r.onCrawlDelay = handler
}

// robotsRetryAt определяет момент, не раньше которого
// можно повторить загрузку robots.txt.
func robotsRetryAt(
	now time.Time,
	retryAfter string,
) time.Time {
	retryAt := now.Add(robotsErrorTTL)

	retryAfter = strings.TrimSpace(retryAfter)

	if retryAfter == "" {
		return retryAt
	}

	// 1. Пытаемся интерпретировать значение
	// как количество секунд.
	seconds, err := strconv.ParseUint(retryAfter, 10, 64)

	if err == nil {
		// Защищаем time.Duration от переполнения.
		if seconds > uint64((1<<63-1)/time.Second) {
			return now.Add(time.Duration(1<<63 - 1))
		}

		serverRetryAt := now.Add(
			time.Duration(seconds) * time.Second,
		)

		if serverRetryAt.After(retryAt) {
			return serverRetryAt
		}

		return retryAt
	}

	// 2. Пытаемся интерпретировать значение
	// как абсолютную HTTP-дату.
	serverRetryAt, err := http.ParseTime(retryAfter)

	if err == nil && serverRetryAt.After(retryAt) {
		return serverRetryAt
	}

	return retryAt
}

// loadRobots загружает robots.txt и возвращает
// группу правил для нашего crawler'а.
// origin содержит схему, хост и порт без пути.
func (r *RobotsCache) loadRobots(
	ctx context.Context,
	origin string,
) (RobotsEntry, error) {
	// 1. Ограничиваем время выполнения запроса.
	ctx, cancel := context.WithTimeout(ctx, robotsTimeout)
	defer cancel()

	// 2. Формируем URL и создаём HTTP-запрос.
	robotsURL := origin + "/robots.txt"

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		robotsURL,
		nil,
	)
	if err != nil {
		return RobotsEntry{}, fmt.Errorf(
			"create robots request: %w", err,
		)
	}

	// 3. Выполняем HTTP-запрос.
	resp, err := r.httpClient.Do(req)
	if err != nil {
		return RobotsEntry{}, fmt.Errorf(
			"execute robots request: %w", err,
		)
	}
	defer resp.Body.Close()

	// 4. Проверяем HTTP-статус.
	switch resp.StatusCode {
	case http.StatusNotFound:
		return RobotsEntry{
			group:     &robotstxt.Group{},
			expiresAt: time.Now().Add(robotsCacheTTL),
		}, nil

	case http.StatusOK:
		// Продолжаем обработку.

	default:
		return RobotsEntry{
			expiresAt: robotsRetryAt(
				time.Now(),
				resp.Header.Get("Retry-After"),
			),
		}, fmt.Errorf(
			"unexpected robots HTTP status: %d",
			resp.StatusCode,
		)
	}

	// 5. Читаем содержимое с ограничением размера.
	body, err := io.ReadAll(
		io.LimitReader(resp.Body, robotsMaxSize+1),
	)
	if err != nil {
		return RobotsEntry{}, fmt.Errorf(
			"read robots body: %w", err,
		)
	}

	if len(body) > robotsMaxSize {
		return RobotsEntry{}, fmt.Errorf(
			"robots.txt exceeds maximum size of %d bytes",
			robotsMaxSize,
		)
	}

	// 6. Разбираем содержимое robots.txt.
	robots, err := robotstxt.FromBytes(body)
	if err != nil {
		return RobotsEntry{}, fmt.Errorf(
			"parse robots.txt: %w", err,
		)
	}

	// 7. Получаем группу правил нашего crawler'а.
	group := robots.FindGroup(r.userAgent)

	// 8. Формируем запись для кеша.
	return RobotsEntry{
		group:     group,
		expiresAt: time.Now().Add(robotsCacheTTL),
	}, nil
}

// getGroup возвращает актуальные правила сайта
// или закешированную ошибку их загрузки.
func (r *RobotsCache) getGroup(
	ctx context.Context,
	origin string,
) (*robotstxt.Group, error) {
	// 1. Проверяем контекст.
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// 2. Ищем актуальную запись в кеше.
	entry, ok := r.entries[origin]

	if ok && time.Now().Before(entry.expiresAt) {
		return entry.group, entry.loadErr
	}

	if !ok && len(r.entries) >= maxRobotsEntries {
		r.prune()

		if len(r.entries) >= maxRobotsEntries {
			return nil, fmt.Errorf(
				"robots cache is full",
			)
		}
	}

	// 3. Загружаем новые правила.
	entry, err := r.loadRobots(ctx, origin)

	if err == nil &&
		entry.group != nil &&
		r.onCrawlDelay != nil {

		handlerErr := r.onCrawlDelay(
			origin,
			entry.group.CrawlDelay,
		)

		if handlerErr != nil {
			entry = RobotsEntry{}
			
			err = fmt.Errorf(
				"set crawl delay: %w",
				handlerErr,
			)
		}
	}

	if err != nil {
		// Отмена родительского контекста не означает,
		// что сайт недоступен.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		entry.group = nil

		entry.loadErr = fmt.Errorf(
			"load robots for %q: %w",
			origin,
			err,
		)

		// Если loadRobots не определил срок запрета,
		// используем стандартный срок.
		retryAt := time.Now().Add(robotsErrorTTL)

		if entry.expiresAt.Before(retryAt) {
			entry.expiresAt = retryAt
		}
	}

	// 4. Кешируем результат.
	r.entries[origin] = entry

	// 5. Возвращаем сохранённый результат.
	return entry.group, entry.loadErr
}

// Allowed проверяет, разрешено ли нашему crawler'у
// посещать указанный URL согласно robots.txt.
func (r *RobotsCache) Allowed(
	ctx context.Context,
	rawURL string,
) (bool, error) {
	// 1. Разбираем URL.
	u, err := url.Parse(rawURL)
	if err != nil {
		return false, fmt.Errorf("parse URL: %w", err)
	}

	// 2. Проверяем корректность URL.
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false, fmt.Errorf(
			"invalid URL: %q", rawURL,
		)
	}

	// 3. Формируем ключ для кеша.
	origin := urlOrigin(u)

	// 4. Получаем актуальную группу правил.
	group, err := r.getGroup(ctx, origin)
	if err != nil {
		return false, err
	}

	// 5. Проверяем путь вместе с параметрами запроса.
	return group.Test(u.RequestURI()), nil
}

// RobotsRedirectPolicy создаёт функцию проверки
// HTTP-перенаправлений согласно robots.txt.
func RobotsRedirectPolicy(
	robots RobotsChecker,
) func(*http.Request, []*http.Request) error {
	return func(
		req *http.Request,
		via []*http.Request,
	) error {
		// 1. Ограничиваем длину цепочки запросов.
		if len(via) >= maxRedirectRequests {
			return fmt.Errorf(
				"too many HTTP redirects",
			)
		}

		// 2. Проверяем новый URL согласно robots.txt.
		allowed, err := robots.Allowed(
			req.Context(),
			req.URL.String(),
		)
		if err != nil {
			return fmt.Errorf(
				"check redirect robots.txt: %w",
				err,
			)
		}

		// 3. Запрещаем переход при необходимости.
		if !allowed {
			return fmt.Errorf(
				"robots.txt disallows redirect to %q",
				req.URL.String(),
			)
		}

		// 4. Разрешаем перенаправление.
		return nil
	}
}

// prune удаляет записи, которые можно безопасно
// восстановить повторной загрузкой robots.txt.
func (r *RobotsCache) prune() {
	now := time.Now()

	for origin, entry := range r.entries {
		if entry.loadErr == nil ||
			!now.Before(entry.expiresAt) {

			delete(r.entries, origin)
		}
	}
}
