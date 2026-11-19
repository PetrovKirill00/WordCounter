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
	// Ожидаем crawler_id, URL и lease_id
	if len(os.Args) != 4 {
		log.Fatal("usage: go run ./cmd/testrenew <crawler_id> <url> <lease_id>")
	}

	conn, err := grpc.NewClient(
		"127.0.0.1:50051",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		log.Fatalf("create gRPC client: %v", err)
	}
	defer conn.Close()

	client := pb.NewWordCountServiceClient(conn)

	// Запрашиваем продление существующей аренды
	response, err := client.RenewLease(
		context.Background(),
		&pb.RenewLeaseRequest{
			CrawlerId: os.Args[1],
			Url:       os.Args[2],
			LeaseId:   os.Args[3],
		},
	)
	if err != nil {
		log.Fatalf("RenewLease failed: %v", err)
	}

	fmt.Println("lease renewed")
	fmt.Println("new expires_at", response.GetExpiresAt().AsTime())
}
