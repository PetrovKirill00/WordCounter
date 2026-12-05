package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"time"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PetrovKirill00/WordCounter/internal/auth"
	"github.com/PetrovKirill00/WordCounter/internal/logging"
	"github.com/PetrovKirill00/WordCounter/internal/server"
	"github.com/PetrovKirill00/WordCounter/internal/storage"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

const (
	databaseURLEnv    = "WORDCOUNT_DATABASE_URL"
	defaultListenAddr = "127.0.0.1:50051"
	tlsCertPath       = "certs/server.crt"
	tlsKeyPath        = "certs/server.key"

	tokenReloadInterval       = 5 * time.Second
	leaseSeconds        int32 = 60
)

func main() {
	if err := run(); err != nil {
		slog.Error(
			"server failed",
			"error", err,
		)

		os.Exit(1)
	}
}

func run() error {
	logLevel := flag.String(
		"log-level",
		"info",
		"logging level: debug, info, warn, error",
	)

	listenAddr := flag.String(
		"listen",
		defaultListenAddr,
		"gRPC server listen address",
	)

	flag.Parse()

	if err := logging.Init(*logLevel); err != nil {
		return fmt.Errorf("initialize logging: %w", err)
	}

	// Получаем строку подключения к PostgreSQL.
	databaseURL := os.Getenv(databaseURLEnv)
	if databaseURL == "" {
		return fmt.Errorf("%s is not set", databaseURLEnv)
	}

	// Корректное завершение по Ctrl+C.
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
	)
	defer stop()

	// Подключаемся к PostgreSQL.
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("create PostgreSQL pool: %w", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}

	slog.Info(
		"PostgreSQL connected",
		"database", pool.Config().ConnConfig.Database,
	)

	store := storage.NewPostgresStorage(pool)

	// Прослушиваем заданный сетевой адрес.
	lis, err := net.Listen("tcp", *listenAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer lis.Close()

	// Настраиваем TLS.
	tlsCredentials, err := credentials.NewServerTLSFromFile(
		tlsCertPath,
		tlsKeyPath,
	)
	if err != nil {
		return fmt.Errorf("load TLS credentials: %w", err)
	}

	// Настраиваем аутентификацию.
	authenticator, err := auth.NewAuthenticator(
		auth.DefaultTokenHashDir,
	)
	if err != nil {
		return fmt.Errorf("create authenticator: %w", err)
	}

	// Создаём gRPC-сервер.
	grpcServer := grpc.NewServer(
		grpc.Creds(tlsCredentials),
		grpc.UnaryInterceptor(
			authenticator.UnaryInterceptor,
		),
	)

	wordCountServer := server.New(store, leaseSeconds)

	pb.RegisterWordCountServiceServer(
		grpcServer,
		wordCountServer,
	)

	go authenticator.Run(ctx, tokenReloadInterval)

	// Корректное завершение gRPC-сервера.
	shutdownDone := make(chan struct{})

	go func() {
		defer close(shutdownDone)

		<-ctx.Done()

		slog.Info("stopping gRPC server")

		grpcServer.GracefulStop()
	}()

	slog.Info(
		"gRPC server started",
		"address", lis.Addr().String(),
		"tls", true,
		"authentication", true,
		"lease_duration", time.Duration(leaseSeconds)*time.Second,
		"token_reload_interval", tokenReloadInterval,
		"log_level", *logLevel,
	)

	start := time.Now()

	err = grpcServer.Serve(lis)

	// Останавливаем фоновые операции и дожидаемся
	// завершения GracefulStop().
	stop()
	<-shutdownDone

	if err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		return fmt.Errorf("serve gRPC: %w", err)
	}

	slog.Info(
		"gRPC server stopped",
		"uptime", time.Since(start).Round(time.Second),
	)

	return nil
}
