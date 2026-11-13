package storage

import (
	"WordCounter/internal/database"
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPostgresStorageAddCountBatch(t *testing.T) {
	databaseURL := os.Getenv("WORDCOUNT_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("WORDCOUNT_DATABASE_URL is not set")
	}

	ctx := context.Background()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	queries := database.New(pool)
	storage := NewPostgresStorage(pool)

	suffix := time.Now().UnixNano()

	clientName := fmt.Sprintf("test_client_%d", suffix)
	word1 := fmt.Sprintf("go%d", suffix)
	word2 := fmt.Sprintf("server%d", suffix)
	url := fmt.Sprintf("https://example.com/%d", suffix)

	roleId, err := queries.GetRoleIDByCode(ctx, "crawler")
	if err != nil {
		t.Fatal(err)
	}
	err = queries.CreateClient(ctx, database.CreateClientParams{
		Name:         clientName,
		IsActive:     true,
		PasswordHash: "test_hash",
		RoleID:       roleId,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Та самая большая транзакция
	batchID, err := storage.AddCountBatch(ctx, AddCountBatchParams{
		ClientName: clientName,
		URL:        &url,
		HappenedAt: time.Now(),
		Items: []CountItem{
			{
				Word:  word1,
				Delta: 2,
			},
			{
				Word:  word2,
				Delta: 1,
			},
		},
	})

	if batchID == 0 {
		t.Fatal("expected non-zero batch id")
	}

	// Проверяем, что слова засчитались другим запросом. Не транзакция.
	wc1, err := queries.GetWordCount(ctx, word1)
	if err != nil {
		t.Fatal(err)
	}

	if wc1.Count != 2 {
		t.Fatalf("word %q count = %d, want 2", word1, wc1.Count)
	}

	wc2, err := queries.GetWordCount(ctx, word2)
	if err != nil {
		t.Fatal(err)
	}

	if wc2.Count != 1 {
		t.Fatalf("word %q count = %d, want 1", word2, wc2.Count)
	}

	batch, err := queries.GetCountBatch(ctx, batchID)
	if err != nil {
		t.Fatal(err)
	}

	if batch.ClientName != clientName {
		t.Fatalf("batch client = %q, want %q", batch.ClientName, clientName)
	}

	if !batch.Url.Valid || batch.Url.String != url {
		t.Fatalf("batch url = %+v, want %q", batch.Url, url)
	}

	items, err := queries.ListBatchItemsByBatch(ctx, batchID)
	if err != nil {
		t.Fatal(err)
	}

	if len(items) != 2 {
		t.Fatalf("batch items count = %d, want 2", len(items))
	}
}
