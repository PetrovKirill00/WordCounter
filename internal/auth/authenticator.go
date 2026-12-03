package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var crawlerIDPattern = regexp.MustCompile(
	CrawlerIDPattern,
)

type Authenticator struct {
	dir string

	mu          sync.RWMutex
	tokenHashes map[string][sha256.Size]byte
}

func loadTokenHashes(
	dir string,
) (map[string][sha256.Size]byte, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf(
			"read token hashes directory: %w", err,
		)
	}

	hashes := make(map[string][sha256.Size]byte)

	for _, entry := range entries {
		name := entry.Name()

		// 1. Игнорируем файлы других форматов.
		if filepath.Ext(name) != TokenHashExtension {
			continue
		}

		// 2. Проверяем, что это обычный файл.
		if !entry.Type().IsRegular() {
			return nil, fmt.Errorf(
				"not a regular file: %q", name,
			)
		}

		// 3. Извлекаем идентификатор crawler.
		crawlerID := strings.TrimSuffix(
			name,
			TokenHashExtension,
		)

		if !crawlerIDPattern.MatchString(crawlerID) {
			return nil, fmt.Errorf(
				"invalid crawler ID: %q", crawlerID,
			)
		}

		// 4. Читаем содержимое файла.
		path := filepath.Join(dir, name)

		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf(
				"read hash file %q: %w", path, err,
			)
		}

		// 5. Декодируем HEX-строку.
		hashString := strings.TrimSpace(string(data))

		decoded, err := hex.DecodeString(hashString)
		if err != nil {
			return nil, fmt.Errorf(
				"decode hash in %q: %w", path, err,
			)
		}

		// 6. Проверяем размер хеша.
		if len(decoded) != sha256.Size {
			return nil, fmt.Errorf(
				"invalid hash length in %q: %d bytes",
				path,
				len(decoded),
			)
		}

		// 7. Преобразуем срез в массив.
		var hash [sha256.Size]byte
		copy(hash[:], decoded)

		// 8. Добавляем запись в map.
		hashes[crawlerID] = hash
	}

	return hashes, nil
}

func NewAuthenticator(
	dir string,
) (*Authenticator, error) {
	hashes, err := loadTokenHashes(dir)
	if err != nil {
		return nil, err
	}

	slog.Info(
		"token hashes loaded",
		"registered_crawlers", len(hashes),
	)

	return &Authenticator{
		dir:         dir,
		tokenHashes: hashes,
	}, nil
}

func (a *Authenticator) Reload() error {
	hashes, err := loadTokenHashes(a.dir)
	if err != nil {
		return err
	}

	a.mu.Lock()

	changed := !maps.Equal(a.tokenHashes, hashes)
	previousCount := len(a.tokenHashes)

	a.tokenHashes = hashes

	a.mu.Unlock()

	if changed {
		slog.Info(
			"token hashes updated",
			"previous_count", previousCount,
			"registered_crawlers", len(hashes),
		)
	}

	return nil
}

func (a *Authenticator) Run(
	ctx context.Context,
	interval time.Duration,
) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return

		case <-ticker.C:
			if err := a.Reload(); err != nil {
				slog.Warn(
					"token reload failed",
					"error", err,
					"retry_in", interval,
				)
			}
		}
	}
}

func (a *Authenticator) Authenticate(
	crawlerID string,
	token string,
) bool {
	receivedHash := sha256.Sum256([]byte(token))

	a.mu.RLock()
	expectedHash, exists := a.tokenHashes[crawlerID]
	a.mu.RUnlock()

	if !exists {
		return false
	}

	return subtle.ConstantTimeCompare(
		receivedHash[:],
		expectedHash[:],
	) == 1
}
