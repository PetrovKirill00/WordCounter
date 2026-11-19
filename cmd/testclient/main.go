package main

import (
	"context"
	"fmt"
	"log"
	"os"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func main() {
	// Ожидаем два аргумента: crawler_id и URL
	if len(os.Args) != 3 {
		log.Fatal("usage: go run ./cmd/testclient <crawler_id> <url>")
	}

	crawlerID := os.Args[1]
	url := os.Args[2]

	// Создаём gRPC-клиентское соединение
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

	// Вызываем удалённый метод AcquireURL
	response, err := client.AcquireURL(
		context.Background(),
		&pb.AcquireURLRequest{
			CrawlerId: crawlerID,
			Url:       url,
		},
	)
	if err != nil {
		log.Fatalf("AcquireURL failed: %v", err)
	}

	// Выводим ответ сервера
	fmt.Println("status:", response.GetStatus())

	if response.GetLeaseId() != "" {
		fmt.Println("lease_id:", response.GetLeaseId())
	}

	if response.GetExpiresAt() != nil {
		fmt.Println("expires_at:", response.GetExpiresAt().AsTime())
	}
}
