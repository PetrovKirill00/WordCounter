package main

import (
	"context"
	"log"
	"net"
	"os"
	"os/signal"
	"time"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PetrovKirill00/WordCounter/internal/auth"
	"github.com/PetrovKirill00/WordCounter/internal/server"
	"github.com/PetrovKirill00/WordCounter/internal/storage"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

const (
	databaseURLEnv = "WORDCOUNT_TEST_DATABASE_URL"
	listenAddr     = "127.0.0.1:50051"
	tlsCertPath    = "certs/server.crt"
	tlsKeyPath     = "certs/server.key"

	tokenReloadInterval       = 5 * time.Second
	leaseSeconds        int32 = 60
)

func main() {

	// Получаем строку подключения к PostgreSQL
	databaseURL := os.Getenv(databaseURLEnv)
	if databaseURL == "" {
		log.Fatal(databaseURLEnv + " is not set")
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
	lis, err := net.Listen("tcp", listenAddr)
	if err != nil {
		log.Fatalf("failed to listen: %v", err)
	}

	tlsCredentials, err := credentials.NewServerTLSFromFile(
		tlsCertPath,
		tlsKeyPath,
	)
	if err != nil {
		log.Fatalf("couldn't read certs: %v", err)
	}

	authenticator, err := auth.NewAuthenticator(auth.DefaultTokenHashDir)
	if err != nil {
		log.Fatalf("create authenticator: %v", err)
	}
	go authenticator.Run(ctx, tokenReloadInterval)

	grpcServer := grpc.NewServer(
		grpc.Creds(tlsCredentials),
		grpc.UnaryInterceptor(
			authenticator.UnaryInterceptor,
		),
	)
	log.Println("TLS is ON")
	log.Println("Crawler authentication is ON")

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
	log.Printf("gRPC server listening on %s", listenAddr)

	if err := grpcServer.Serve(lis); err != nil {
		log.Fatalf("gRPC server failed: %v", err)
	}
}
