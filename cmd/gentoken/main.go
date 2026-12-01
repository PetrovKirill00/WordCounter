package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"

	"github.com/PetrovKirill00/WordCounter/internal/auth"
)

func generateToken() (string, error) {
	var data [auth.TokenSize]byte

	_, err := rand.Read(data[:])
	if err != nil {
		return "", err
	}

	return hex.EncodeToString(data[:]), nil
}

func saveTokenHash(
	dir string,
	crawlerID string,
	hash [sha256.Size]byte,
) (string, error) {
	// Создаём директорию для хешей.
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}

	path := filepath.Join(
		dir,
		crawlerID+auth.TokenHashExtension,
	)

	// Создаём временный файл.
	file, err := os.CreateTemp(dir, ".token-*.tmp")
	if err != nil {
		return "", err
	}

	tempPath := file.Name()

	defer os.Remove(tempPath)
	defer file.Close()

	// Записываем хеш в HEX-формате.
	hashString := hex.EncodeToString(hash[:])

	if _, err := file.WriteString(hashString + "\n"); err != nil {
		return "", err
	}

	// Завершаем запись.
	if err := file.Close(); err != nil {
		return "", err
	}

	// Публикуем готовый файл без перезаписи
	// уже существующего хеша.
	if err := os.Link(tempPath, path); err != nil {
		if errors.Is(err, os.ErrExist) {
			return "", fmt.Errorf(
				"crawler %q already registered",
				crawlerID,
			)
		}

		return "", err
	}

	return path, nil
}

func main() {
	crawlerID := flag.String("id", "", "crawler identifier")

	flag.Parse()

	matched, err := regexp.MatchString(
		auth.CrawlerIDPattern,
		*crawlerID,
	)
	if err != nil {
		log.Fatal(err)
	}
	if !matched {
		log.Fatal("invalid crawler ID: expected crawler-XXX")
	}

	token, err := generateToken()
	if err != nil {
		log.Fatalf("generate token: %v", err)
	}

	hash := sha256.Sum256([]byte(token))

	path, err := saveTokenHash(
		auth.DefaultTokenHashDir,
		*crawlerID,
		hash,
	)
	if err != nil {
		log.Fatalf("save token hash: %v", err)
	}

	fmt.Printf("Crawler ID: %s\n", *crawlerID)
	fmt.Printf("Token: %s\n", token)
	fmt.Printf("Hash saved to: %s\n", path)
	fmt.Println("Save the token securely.")
}
