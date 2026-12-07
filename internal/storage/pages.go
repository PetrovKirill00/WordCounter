package storage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/PetrovKirill00/WordCounter/internal/db"
	"github.com/jackc/pgx/v5"
)

var ErrInvalidWordCounts = errors.New("invalid word counts")
var ErrLeaseNotRenewable = errors.New("lease cannot be renewed")
var ErrSubmitLeaseNotActive = errors.New("lease is not active")

type AcquireStatus int

const (
	AcquireStatusAcquired AcquireStatus = iota + 1
	AcquireStatusBusy
	AcquireStatusCompleted
)

type AcquireResult struct {
	Status    AcquireStatus
	LeaseID   string
	ExpiresAt time.Time
}

func (s *PostgresStorage) AcquireURL(
	ctx context.Context,
	url string,
	crawlerID string,
	leaseSeconds int32,
) (AcquireResult, error) {
	// Продолжительность аренды должна быть положительной
	if leaseSeconds <= 0 {
		return AcquireResult{}, fmt.Errorf("lease duration must be positive")
	}

	// Пытаемся зарезервировать URL или заменить просроченную аренду
	lease, err := s.queries.TryAcquireURL(
		ctx,
		db.TryAcquireURLParams{
			Url:          url,
			CrawlerID:    crawlerID,
			LeaseSeconds: leaseSeconds,
		},
	)

	// Удачное резервирование
	if err == nil {
		return AcquireResult{
			Status:    AcquireStatusAcquired,
			LeaseID:   lease.LeaseID,
			ExpiresAt: lease.LeaseExpiresAt.Time,
		}, nil
	}

	// Разбираемся в чём ошибка

	// pgx.ErrNoRows означает, что INSERT и UPDATE не изменили ни одной строки:
	// URL уже обработан, либо его аренда ещё действует.
	// Если ошибка другая, то возвращаем её вызывающему коду
	if !errors.Is(err, pgx.ErrNoRows) {
		return AcquireResult{}, fmt.Errorf("try acquire URL: %w", err)
	}

	// Аренда не выдана. Разберёмся почему
	page, err := s.queries.GetPage(ctx, url)
	if err != nil {
		// Провалился сам запрос
		return AcquireResult{}, fmt.Errorf("get page: %w", err)
	}

	// URL уже обработан
	if page.CompletedAt.Valid {
		return AcquireResult{
			Status: AcquireStatusCompleted,
		}, nil
	}

	// URL сейчас обрабатывается
	return AcquireResult{
		Status: AcquireStatusBusy,
	}, nil
}

func (s *PostgresStorage) RenewLease(
	ctx context.Context,
	url string,
	crawlerID string,
	leaseID string,
	leaseSeconds int32,
) (time.Time, error) {
	// Продолжительность аренды должна быть положительной
	if leaseSeconds <= 0 {
		return time.Time{}, fmt.Errorf("lease duration must be positive")
	}

	// Пытаемся продлить существующую действующую аренду
	expiresAt, err := s.queries.RenewLease(
		ctx,
		db.RenewLeaseParams{
			Url:          url,
			CrawlerID:    crawlerID,
			LeaseID:      leaseID,
			LeaseSeconds: leaseSeconds,
		},
	)

	// Ни одна запись не подошла условиям SQL-запроса.
	// Аренда истекла, уже завершена или не принадлежит crawler'у
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, ErrLeaseNotRenewable
	}

	// Другая ошибка означает сбой при выполнении SQL-запроса
	if err != nil {
		return time.Time{}, fmt.Errorf("renew lease: %w", err)
	}

	// Аренда успешно продлена. Возвращаем новый срок окончания
	return expiresAt.Time, nil
}

func (s *PostgresStorage) SubmitResult(
	ctx context.Context,
	url string,
	crawlerID string,
	leaseID string,
	wordCounts map[string]int64,
) error {
	// Проверяем полученные данные и собираем слова
	words := make([]string, 0, len(wordCounts))

	for word, count := range wordCounts {
		if strings.TrimSpace(word) == "" {
			return fmt.Errorf("%w: empty word", ErrInvalidWordCounts)
		}
		if count <= 0 {
			return fmt.Errorf(
				"%w: not positive count for %q",
				ErrInvalidWordCounts,
				word,
			)
		}

		words = append(words, word)
	}

	// Сортируем слова, чтобы все транзакции
	// захватывали блокировки в одинаковом порядке
	sort.Strings(words)

	// Начинаем транзакцию.
	// 1. Проверяем, что crawler владеет действующей арендой URL
	// 2. Помечаем страницу обработанной
	// 3. Прибавляем количества слов к глобальной статистике
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// Создаём sqlc-запросы, работающие внутри транзакции
	qtx := s.queries.WithTx(tx)

	// Проверяем право crawler'а на URL
	// и отмечаем страницу обработанной
	_, err = qtx.CompletePage(
		ctx,
		db.CompletePageParams{
			Url:       url,
			CrawlerID: crawlerID,
			LeaseID:   leaseID,
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		// Проверяем, не был ли этот результат
		// уже успешно сохранён ранее.
		page, err := qtx.GetPage(ctx, url)

		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSubmitLeaseNotActive
		}

		if err != nil {
			return fmt.Errorf(
				"get page after failed completion: %w",
				err,
			)
		}

		if page.CompletedAt.Valid &&
			page.CrawlerID == crawlerID &&
			page.LeaseID.String() == leaseID {

			slog.Debug(
				"duplicate submission acknowledged",
				"crawler_id", crawlerID,
				"url", url,
			)

			// Результат этой аренды уже сохранён.
			// Повторно прибавлять слова не нужно.
			return nil
		}

		return ErrSubmitLeaseNotActive
	}
	if err != nil {
		return fmt.Errorf("complete page: %w", err)
	}

	// Прибавляем количества к общей статистике
	// в строго определённом порядке
	for _, word := range words {
		count := wordCounts[word]

		err := qtx.AddWordCount(
			ctx,
			db.AddWordCountParams{
				Word:  word,
				Delta: count,
			},
		)
		if err != nil {
			return fmt.Errorf("add word count %q: %w", word, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	return nil
}
