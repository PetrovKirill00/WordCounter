package storage

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestSubmitResultIntegration проверяет работу SubmitResult
// с настоящей PostgreSQL
func TestSubmitResultIntegration(t *testing.T) {
	ctx := context.Background()

	// Получаем адрес отдельной тестовой базы данных
	databaseURL := os.Getenv("WORDCOUNT_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("WORDCOUNT_TEST_DATABASE_URL is not set")
	}

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}

	store := NewPostgresStorage(pool)

	// Создаём уникальные данные для этого теста
	id := time.Now().UnixNano()
	url := fmt.Sprintf("https://example.com/test-submit-%d", id)
	word := fmt.Sprintf("testword%d", id)
	crawlerID := "test-crawler"

	// После теста удаляем создание записи
	defer func() {
		_, err := pool.Exec(
			context.Background(),
			"DELETE FROM pages WHERE url = $1",
			url,
		)
		if err != nil {
			t.Error(err)
		}

		_, err = pool.Exec(
			context.Background(),
			"DELETE FROM word_counts WHERE word = $1",
			word,
		)
		if err != nil {
			t.Error(err)
		}
	}()

	// 1. Получаем аренду для новой страницы
	lease, err := store.AcquireURL(
		ctx, url, crawlerID, 60,
	)
	if err != nil {
		t.Fatal(err)
	}

	if lease.Status != AcquireStatusAcquired {
		t.Fatalf("expected ACQUIRED, got %v", lease.Status)
	}

	// 2. Отправляем результат обработки страницы
	err = store.SubmitResult(
		ctx,
		url,
		crawlerID,
		lease.LeaseID,
		map[string]int64{
			word: 3,
		},
	)
	if err != nil {
		t.Fatalf("SubmitResult failed: %v", err)
	}

	// 3. Проверяем, что страница отмечена обработанной
	var completed bool

	err = pool.QueryRow(
		ctx,
		"SELECT completed_at IS NOT NULL FROM pages WHERE url = $1",
		url,
	).Scan(&completed)

	if err != nil {
		t.Fatal(err)
	}
	if !completed {
		t.Fatal("page must be completed")
	}

	// 4. Проверяем, что в БД записано ровно 3 слова
	var count int64

	err = pool.QueryRow(
		ctx,
		"SELECT count FROM word_counts WHERE word = $1",
		word,
	).Scan(&count)

	if err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("count = %d, want 3", count)
	}

	// 5. Пытаемся повторно отправить тот же результат
	err = store.SubmitResult(
		ctx,
		url,
		crawlerID,
		lease.LeaseID,
		map[string]int64{
			word: 3,
		},
	)

	// Повтроная отправка должна быть отклонена
	if !errors.Is(err, ErrSubmitLeaseNotActive) {
		t.Fatalf("expected ErrSubmitLeaseNotActive, got %v", err)
	}

	// 6. Убеждаемся, что слова не посчитались дважды
	err = pool.QueryRow(
		ctx,
		"SELECT count FROM word_counts WHERE word = $1",
		word,
	).Scan(&count)

	if err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("duplicate submission: count = %d, want 3", count)
	}
}

func TestSubmitResultRollbackIntegration(t *testing.T) {
	ctx := context.Background()

	// Получаем адрес отдельной тестовой базы данных
	databaseURL := os.Getenv("WORDCOUNT_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("WORDCOUNT_TEST_DATABASE_URL is not set")
	}

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}

	store := NewPostgresStorage(pool)

	// Подготавливаем уникальные тестовые данные
	id := time.Now().UnixNano()
	url := fmt.Sprintf("https://example.com/test-rollback-%d", id)
	overflowWord := fmt.Sprintf("overflow%d", id)
	otherWord := fmt.Sprintf("other%d", id)
	crawlerID := "test-crawler"

	// Очищаем тестовые записи после завершения
	defer func() {
		_, err := pool.Exec(
			context.Background(),
			"DELETE FROM pages WHERE url = $1",
			url,
		)
		if err != nil {
			t.Error(err)
		}
		_, err = pool.Exec(
			context.Background(),
			"DELETE FROM word_counts WHERE word in ($1, $2)",
			overflowWord,
			otherWord,
		)
		if err != nil {
			t.Error(err)
		}
	}()

	lease, err := store.AcquireURL(
		ctx, url, crawlerID, 60,
	)
	if err != nil {
		t.Fatal(err)
	}
	if lease.Status != AcquireStatusAcquired {
		t.Fatalf("expected ACQUIRED, got %v", lease.Status)
	}

	// Создаём слово с максимально возможным BIGINT
	_, err = pool.Exec(
		ctx,
		"INSERT INTO word_counts (word, count) VALUES ($1, $2)",
		overflowWord,
		int64(math.MaxInt64),
	)
	if err != nil {
		t.Fatal(err)
	}

	// Пытаемся сохранить результат.
	// Прибавление единицы к MaxInt64 вызовет ошибку PostgreSQL
	err = store.SubmitResult(
		ctx,
		url,
		crawlerID,
		lease.LeaseID,
		map[string]int64{
			overflowWord: 1,
			otherWord:    3,
		},
	)

	if err == nil {
		t.Fatal("expected SQL overflow error")
	}

	// Проверяем, что completed_at остался NULL
	// Значит, первый UPDATE внутри транзакции откатился
	var notCompleted bool

	err = pool.QueryRow(
		ctx,
		"SELECT completed_at IS NULL FROM pages WHERE url = $1",
		url,
	).Scan(&notCompleted)

	if err != nil {
		t.Fatal(err)
	}
	if !notCompleted {
		t.Fatal("page was completed despite transaction failure")
	}

	// Проверяем, что исходный счётчик не изменился
	var count int64

	err = pool.QueryRow(
		ctx,
		"SELECT count FROM word_counts WHERE word = $1",
		overflowWord,
	).Scan(&count)

	if err != nil {
		t.Fatal(err)
	}
	if count != math.MaxInt64 {
		t.Fatalf("count changed after rollback: %d", count)
	}

	// Другого слова тоже не должно быть в базе
	err = pool.QueryRow(
		ctx,
		"SELECT count FROM word_counts WHERE word = $1",
		otherWord,
	).Scan(&count)

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("expected no other word after rollback, got %v", err)
	}
}
