package main

import (
	"WordCounter/internal/storage"
	"context"
	"fmt"
	"os"

	"WordCounter/internal/httpserver"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	databaseURL := os.Getenv("WORDCOUNT_DATABASE_URL")
	if databaseURL == "" {
		fmt.Fprintln(os.Stderr, "WORDCOUNT_DATABASE_URL is not set")
		fmt.Fprintln(os.Stderr, "use $env:WORDCOUNT_DATABASE_URL = \"postgres://postgres:YOUR_PASSWORD@localhost:5432/word_count?sslmode=disable\"")
		os.Exit(1)
	}

	ctx := context.Background()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer pool.Close()

	store := storage.NewPostgresStorage(pool)

	if err := httpserver.ListenAndServe(":8080", store); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
