package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"
	"golang.org/x/net/html"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func countWords(text string) map[string]int64 {
	counts := make(map[string]int64)

	words := strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})

	for _, word := range words {
		word = strings.ToLower(word)

		counts[word]++
	}

	return counts
}

func extractText(body []byte) (string, error) {
	// Превращаем body []byte в io.Reader
	reader := bytes.NewReader(body)

	// Разбираем HTML в дерево узлов
	doc, err := html.Parse(reader)
	if err != nil {
		return "", fmt.Errorf("parse HTML: %w", err)
	}

	var parts []string

	var walk func(n *html.Node, insideBody bool)

	walk = func(n *html.Node, insideBody bool) {
		// Проверяем HTML-элементы
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "noscript", "template", "svg":
				return
			case "body":
				insideBody = true
			}
		}

		// Собираем текст внутри body
		if insideBody && n.Type == html.TextNode {
			text := strings.TrimSpace(n.Data)
			if text != "" {
				parts = append(parts, text)
			}
		}

		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, insideBody)
		}
	}

	walk(doc, false)

	return strings.Join(parts, " "), nil
}

func fetchURL(ctx context.Context, rawURL string) ([]byte, error) {
	// Максимальный допустимый размер страницы сейчас - 1Миб
	const maxPageBytes int64 = 1 << 20

	// Создаём дочерний контекст с таймаутом 10 секунд
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// Формируем HTTP GET-запрос
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		rawURL,
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("create HTTP request: %w", err)
	}

	// Создаём клиент
	client := &http.Client{}

	// Отправляем запрос
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send HTTP request: %w", err)
	}
	defer resp.Body.Close()

	// Выводим информацию об ответе
	fmt.Println("HTTP status:", resp.Status)
	fmt.Println("Content-Type:", resp.Header.Get("Content-Type"))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("unexpected HTTP status: %s", resp.Status)
	}

	// Ограничиваем количество читаемых байтов
	limitedReader := io.LimitReader(resp.Body, maxPageBytes+1)

	body, err := io.ReadAll(limitedReader)
	if err != nil {
		return nil, fmt.Errorf("read HTTP response body: %w", err)
	}

	// Если прочитали maxPageBytes+1, то считаем, что размер страницы
	// превышает допустимый
	if int64(len(body)) > maxPageBytes {
		return nil, fmt.Errorf("HTTP response body exceeds %d bytes", maxPageBytes)
	}

	return body, nil
}

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: go run ./cmd/crawler <crawler_id> <url>")
	}
	crawlerID := os.Args[1]
	url := os.Args[2]

	// Создаём клиентское gRPC-соединение
	conn, err := grpc.NewClient(
		"127.0.0.1:50051",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		log.Fatalf("create gRPC client: %v", err)
	}
	defer conn.Close()

	// Создаём клиент для нашего WordCountService
	client := pb.NewWordCountServiceClient(conn)

	rootCtx := context.Background()

	// Даём запросу не больше 5 секунд
	acquireCtx, aqcuireCancel := context.WithTimeout(
		rootCtx,
		5*time.Second,
	)

	// Спрашиваем сервер, можно ли обработать URL
	response, err := client.AcquireURL(
		acquireCtx,
		&pb.AcquireURLRequest{
			CrawlerId: crawlerID,
			Url:       url,
		},
	)
	aqcuireCancel()

	if err != nil {
		log.Fatalf("AcquireURL failed: %v", err)
	}

	// Разбираем ответ сервера
	switch response.GetStatus() {
	case pb.AcquireURLStatus_ACQUIRE_URL_STATUS_ACQUIRED:
		fmt.Println("URL acquired")
		fmt.Println("lease_id:", response.GetLeaseId())
		fmt.Println("expires_at:", response.GetExpiresAt().AsTime())

		body, err := fetchURL(rootCtx, url)
		if err != nil {
			log.Fatalf("fetch URL: %v", err)
		}

		fmt.Printf("Downloaded %d bytes\n", len(body))

		// Извлекаем текст из HTML
		text, err := extractText(body)
		if err != nil {
			log.Fatalf("extract text: %v", err)
		}

		// Подсчитываем слова
		counts := countWords(text)

		// Формируем gRPC-запрос
		submitReq := &pb.SubmitResultRequest{
			CrawlerId:  crawlerID,
			Url:        url,
			LeaseId:    response.GetLeaseId(),
			WordCounts: counts,
		}

		submitCtx, submitCancel := context.WithTimeout(
			rootCtx,
			5*time.Second,
		)

		_, err = client.SubmitResult(submitCtx, submitReq)
		submitCancel()

		if err != nil {
			log.Fatalf("SubmitResult failed: %v", err)
		}

	case pb.AcquireURLStatus_ACQUIRE_URL_STATUS_BUSY:
		fmt.Println("URL is currently being processed")

	case pb.AcquireURLStatus_ACQUIRE_URL_STATUS_COMPLETED:
		fmt.Println("URL has already been processed")

	default:
		log.Fatalf("unknown acquire status: %v", response.GetStatus())
	}
}
