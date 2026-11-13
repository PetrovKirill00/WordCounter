package storage

import (
	"WordCounter/internal/wordcounter"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"WordCounter/internal/database"
)

var ErrNotFound = errors.New("not found")

type PostgresStorage struct {
	pool    *pgxpool.Pool
	queries *database.Queries
}

func NewPostgresStorage(pool *pgxpool.Pool) *PostgresStorage {
	return &PostgresStorage{
		pool:    pool,
		queries: database.New(pool),
	}
}

type CountItem struct {
	Word  string
	Delta int64
}

type AddCountBatchParams struct {
	ClientName string
	URL        *string
	Items      []CountItem

	// Если zero value, будет использовано time.Now().
	HappenedAt time.Time
}

func toPgTimestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{
		Time:  t,
		Valid: true,
	}
}

func toPgNullableText(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{
			Valid: false,
		}
	}

	return pgtype.Text{
		String: *s,
		Valid:  true,
	}
}

func (s *PostgresStorage) AddCountBatch(ctx context.Context, params AddCountBatchParams) (int64, error) {
	if params.ClientName == "" {
		return 0, errors.New("client name is empty")
	}

	if params.URL != nil && strings.TrimSpace(*params.URL) == "" {
		return 0, errors.New("url is empty")
	}

	if len(params.Items) == 0 {
		return 0, errors.New("count batch is empty")
	}

	seenWords := make(map[string]struct{}, len(params.Items))
	for _, item := range params.Items {
		if item.Word == "" {
			return 0, errors.New("word is empty")
		}
		if item.Delta == 0 {
			return 0, fmt.Errorf("delta for word %q is zero", item.Word)
		}
		if _, exists := seenWords[item.Word]; exists {
			return 0, fmt.Errorf("duplicate word in batch: %q", item.Word)
		}
		seenWords[item.Word] = struct{}{}
	}

	happenedAt := params.HappenedAt
	if happenedAt.IsZero() {
		happenedAt = time.Now()
	}

	pgHappenedAt := toPgTimestamptz(happenedAt)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := s.queries.WithTx(tx)

	isActive, err := qtx.CheckClientActive(ctx, params.ClientName)
	if err != nil {
		return 0, err
	}
	if !isActive {
		return 0, fmt.Errorf("client %q does not exist or is not active", params.ClientName)
	}

	batchID, err := qtx.CreateCountBatch(ctx, database.CreateCountBatchParams{
		HappenedAt: pgHappenedAt,
		ClientName: params.ClientName,
		Url:        toPgNullableText(params.URL),
	})
	if err != nil {
		return 0, err
	}

	for _, item := range params.Items {
		err = qtx.UpsertWordCount(ctx, database.UpsertWordCountParams{
			Word:  item.Word,
			Delta: item.Delta,
		})
		if err != nil {
			return 0, err
		}

		err = qtx.InsertCountBatchItem(ctx, database.InsertCountBatchItemParams{
			BatchID: batchID,
			Word:    item.Word,
			Delta:   item.Delta,
		})
		if err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}

	return batchID, nil
}

func (s *PostgresStorage) GetWordCount(ctx context.Context, word string) (database.WordCount, error) {
	if word == "" {
		return database.WordCount{}, errors.New("word is empty")
	}
	result, err := s.queries.GetWordCount(ctx, word)
	if errors.Is(err, pgx.ErrNoRows) {
		return database.WordCount{}, ErrNotFound
	}
	return result, err
}

func (s *PostgresStorage) DeleteWordCompletely(ctx context.Context, word string) error {
	if word == "" {
		return errors.New("word is empty")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := s.queries.WithTx(tx)

	if err := qtx.DeleteWord(ctx, word); err != nil {
		return err
	}

	if err := qtx.DeleteEmptyBatches(ctx); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func (s *PostgresStorage) DeleteZeroCountWordsCompletely(ctx context.Context) ([]string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := s.queries.WithTx(tx)

	deletedWords, err := qtx.DeleteZeroCountWords(ctx)
	if err != nil {
		return nil, err
	}

	if err := qtx.DeleteEmptyBatches(ctx); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return deletedWords, nil
}

func (s *PostgresStorage) ListCounts(ctx context.Context) ([]wordcounter.WordCount, error) {
	rows, err := s.queries.ListWordCounts(ctx)
	if err != nil {
		return nil, err
	}

	result := make([]wordcounter.WordCount, 0, len(rows))
	for _, row := range rows {
		result = append(result, wordcounter.WordCount{
			Word:  row.Word,
			Count: row.Count,
		})
	}
	return result, nil
}

var ErrClientAlreadyExists = errors.New("this client already exists")

func (s *PostgresStorage) CreateClient(ctx context.Context, clientName, password string) error {
	if clientName == "" {
		return errors.New("empty client name")
	}
	if password == "" {
		return errors.New("password is empty")
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	id, err := s.queries.GetRoleIDByCode(ctx, "crawler")
	if err != nil {
		return err
	}
	cp := database.CreateClientParams{
		Name:         clientName,
		IsActive:     false,
		PasswordHash: hash,
		RoleID:       id,
	}
	err = s.queries.CreateClient(ctx, cp)

	var pgErr *pgconn.PgError

	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrClientAlreadyExists
	}
	return err
}

var ErrInvalidCredentials = errors.New("invalid credentials")

func (s *PostgresStorage) AuthenticateClient(ctx context.Context, clientName, password string) (string, error) {
	cli, err := s.queries.GetClient(ctx, clientName)
	if errors.Is(err, pgx.ErrNoRows) {
		// Если клиент не найден
		return "", ErrInvalidCredentials
	}
	if err != nil {
		return "", err
	}
	if !checkPassword(password, cli.PasswordHash) {
		return "", ErrInvalidCredentials
	}
	if !cli.IsActive {
		return "", ErrInvalidCredentials
	}
	rc, err := s.queries.GetRoleCodeByID(ctx, cli.RoleID)
	if err != nil {
		return "", err
	}
	return rc, nil
}

var ErrClientNotFound = errors.New("client not found")

func (s *PostgresStorage) SetClientActive(ctx context.Context, clientName string, isActive bool) error {
	if clientName == "" {
		return errors.New("empty client name")
	}
	cp := database.SetClientActiveParams{
		Name:     clientName,
		IsActive: isActive,
	}
	rowsAffected, err := s.queries.SetClientActive(ctx, cp)

	if err != nil {
		return err
	}

	if rowsAffected == 0 {
		return ErrClientNotFound
	}

	return nil
}

func (s *PostgresStorage) ListClients(ctx context.Context) ([]database.ListClientsRow, error) {
	return s.queries.ListClients(ctx)
}
