package server_test

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"sync"
	"testing"
	"time"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"

	"github.com/PetrovKirill00/WordCounter/internal/server"
	"github.com/PetrovKirill00/WordCounter/internal/storage"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func TestConcurrentAcquireURLGRPC(t *testing.T) {
	// 1. Подключиться к тестовой PostgreSQL
	databaseURL := os.Getenv("WORDCOUNT_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("WORDCOUNT_TEST_DATABASE_URL is not set")
	}

	// 2. Создать PostgresStorage

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}

	store := storage.NewPostgresStorage(pool)

	// 3. Создать gRPC-сервер

	grpcServer := grpc.NewServer()

	const leaseSeconds int32 = 60

	wordCountServer := server.New(store, leaseSeconds)

	pb.RegisterWordCountServiceServer(
		grpcServer,
		wordCountServer,
	)

	defer grpcServer.Stop()

	// 4. Запустить сервер на свободном порту

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}

	go func() {
		_ = grpcServer.Serve(lis)
	}()

	address := lis.Addr().String()

	// Говорим, что сервер запущен
	log.Printf("gRPC server listening on %v", address)

	// 5. Создать двух gRPC-клиентов
	// Создаём gRPC-клиентское соединение
	conn1, err := grpc.NewClient(
		address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		log.Fatalf("create gRPC client: %v", err)
	}
	defer conn1.Close()
	client1 := pb.NewWordCountServiceClient(conn1)

	conn2, err := grpc.NewClient(
		address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		log.Fatalf("create gRPC client: %v", err)
	}
	defer conn2.Close()
	client2 := pb.NewWordCountServiceClient(conn2)

	// 6. Конкурентно вызвать AcquireURL

	id := time.Now().UnixNano()
	url := fmt.Sprintf("https://example.com/concurrent-%d", id)

	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer cleanupCancel()

		if _, err := pool.Exec(
			cleanupCtx,
			"DELETE FROM pages WHERE url = $1",
			url,
		); err != nil {
			t.Error(err)
		}
	}()

	var wg sync.WaitGroup
	start := make(chan struct{})
	wg.Add(2)

	var first, second *pb.AcquireURLResponse
	var err1, err2 error

	go func() {
		defer wg.Done()
		<-start
		first, err1 = client1.AcquireURL(
			ctx,
			&pb.AcquireURLRequest{
				CrawlerId: "crawler-1",
				Url:       url,
			},
		)
	}()

	go func() {
		defer wg.Done()
		<-start
		second, err2 = client2.AcquireURL(
			ctx,
			&pb.AcquireURLRequest{
				CrawlerId: "crawler-2",
				Url:       url,
			},
		)
	}()

	close(start)
	wg.Wait()

	// 7. Проверить результаты
	if err1 != nil {
		t.Fatal(err1)
	}

	if err2 != nil {
		t.Fatal(err2)
	}

	acquired := 0
	busy := 0
	if first.Status == pb.AcquireURLStatus_ACQUIRE_URL_STATUS_ACQUIRED {
		acquired += 1
	} else if first.Status == pb.AcquireURLStatus_ACQUIRE_URL_STATUS_BUSY {
		busy += 1
	} else {
		t.Errorf("unexpected status from crawler-1: %v", first.GetStatus())
	}

	if second.Status == pb.AcquireURLStatus_ACQUIRE_URL_STATUS_ACQUIRED {
		acquired += 1
	} else if second.Status == pb.AcquireURLStatus_ACQUIRE_URL_STATUS_BUSY {
		busy += 1
	} else {
		t.Errorf("unexpected status from crawler-2: %v", first.GetStatus())
	}

	if acquired != 1 || busy != 1 {
		t.Fatalf("expected acquired 1, busy 1 got acquired %d, busy %d", acquired, busy)
	}

}
