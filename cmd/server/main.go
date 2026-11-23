package main

import (
	"context"
	"log"
	"net"
	"os"
	"os/signal"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PetrovKirill00/WordCounter/internal/server"
	"github.com/PetrovKirill00/WordCounter/internal/storage"
	"google.golang.org/grpc"
)

func main() {

	// Получаем строку подключения к PostgreSQL
	databaseURL := os.Getenv("WORDCOUNT_TEST_DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("WORDCOUNT_TEST_DATABASE_URL is not set")
	}

	// Корректное завершение по ctrl+c
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
	)
	defer stop()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		log.Fatalf("failed to create pool: %v", err)
	}
	defer pool.Close()

	// На всякий случай проверяем подключение к PostgreSQL
	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("failed to connect to PostgreSQL: %v", err)
	}

	log.Println("PostgreSQL connection established")

	store := storage.NewPostgresStorage(pool)

	// Пока разрешаем только локальные подключения
	lis, err := net.Listen("tcp", "127.0.0.1:50051")
	if err != nil {
		log.Fatalf("failed to listen: %v", err)
	}

	grpcServer := grpc.NewServer()

	// Время продолжительности аренды для локального тестирования
	const leaseSeconds int32 = 60

	wordCountServer := server.New(store, leaseSeconds)

	pb.RegisterWordCountServiceServer(
		grpcServer,
		wordCountServer,
	)

	go func() {
		<-ctx.Done()
		log.Println("stopping gRPC server...")
		grpcServer.GracefulStop()
	}()

	// Говорим, что сервер запущен
	log.Println("gRPC server listening on 127.0.0.1:50051")

	if err := grpcServer.Serve(lis); err != nil {
		log.Fatalf("gRPC server failed: %v", err)
	}
}
