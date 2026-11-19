package storage

import (
	"github.com/PetrovKirill00/WordCounter/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStorage struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewPostgresStorage(pool *pgxpool.Pool) *PostgresStorage {
	return &PostgresStorage{
		pool:    pool,
		queries: db.New(pool),
	}
}
