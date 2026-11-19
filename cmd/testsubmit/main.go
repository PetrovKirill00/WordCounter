package main

import (
	"context"
	"fmt"
	"log"
	"time"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

func main() {
	conn, err := grpc.NewClient(
		"127.0.0.1:50051",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	client := pb.NewWordCountServiceClient(conn)

	// Ограничиваем время выполнения тестовых запросов
	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	// Уникальный URL, чтобы другие запуски не мешали тесту
	id := time.Now().UnixNano()
	url := fmt.Sprintf("https://example.com/grpc-submit-%d", id)
	word := fmt.Sprintf("grpc_test_word_%d", id)
	crawlerID := "grpc-test-crawler"

	// Получаем аренду
	acquireResp, err := client.AcquireURL(
		ctx,
		&pb.AcquireURLRequest{
			CrawlerId: crawlerID,
			Url:       url,
		},
	)
	if err != nil {
		log.Fatalf("AcquireURL failed: %v", err)
	}

	if acquireResp.GetStatus() != pb.AcquireURLStatus_ACQUIRE_URL_STATUS_ACQUIRED {
		log.Fatalf("expected ACQUIRED, got %v", acquireResp.GetStatus())
	}

	leaseID := acquireResp.GetLeaseId()
	if leaseID == "" {
		log.Fatal("AcquireURL returned empty lease_id")
	}

	log.Printf("AcquireURL successful: lease_id=%s", leaseID)

	// 2. Отправляем результат обработки страницы
	submitReq := &pb.SubmitResultRequest{
		CrawlerId: crawlerID,
		Url:       url,
		LeaseId:   leaseID,
		WordCounts: map[string]int64{
			word: 3,
		},
	}

	_, err = client.SubmitResult(ctx, submitReq)
	if err != nil {
		log.Fatalf("SubmitResult failed: %v", err)
	}

	log.Println("SubmitResult successful")

	// 3. Проверяем защиту от повторной отправки
	_, err = client.SubmitResult(ctx, submitReq)

	if status.Code(err) != codes.FailedPrecondition {
		log.Fatalf(
			"expected FailedPrecondition, got %v",
			err,
		)
	}

	log.Println("Duplicate SubmitResult rejected correctly")

	// 4. Проверяем, что страница уже обработана
	acquireResp, err = client.AcquireURL(
		ctx,
		&pb.AcquireURLRequest{
			CrawlerId: crawlerID,
			Url:       url,
		},
	)
	if err != nil {
		log.Fatalf("second AcquireURL failed: %v", err)
	}

	if acquireResp.GetStatus() != pb.AcquireURLStatus_ACQUIRE_URL_STATUS_COMPLETED {
		log.Fatalf(
			"expected COMPLETED, got %v",
			acquireResp.GetStatus(),
		)
	}

	log.Println("Page status is COMPLETED")

	// Выводим данные для проверки в pgAdmin
	fmt.Println()
	fmt.Println("ALL GRPC CHECKS PASSED")
	fmt.Println("URL:", url)
	fmt.Println("Word:", word)
}
