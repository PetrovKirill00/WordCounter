package server_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"log"
	"math/big"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"
	"github.com/PetrovKirill00/WordCounter/internal/server"
	"github.com/PetrovKirill00/WordCounter/internal/storage"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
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

func newTLSTestCertificate(
	t *testing.T,
	serial int64,
) (tls.Certificate, *x509.Certificate) {
	t.Helper()

	// 1. Генерируем приватный RSA-ключ.
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate private key: %v", err)
	}

	// 2. Описываем будущий сертификат.
	now := time.Now()

	template := &x509.Certificate{
		SerialNumber: big.NewInt(serial),

		Subject: pkix.Name{
			CommonName: "WordCount Test Server",
		},

		NotBefore: now.Add(-time.Hour),
		NotAfter:  now.Add(time.Hour),

		DNSNames: []string{"localhost"},
		IPAddresses: []net.IP{
			net.ParseIP("127.0.0.1"),
		},

		KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{
			x509.ExtKeyUsageServerAuth,
		},

		BasicConstraintsValid: true,
		IsCA:                  false,
	}

	// 3. Создаём самоподписанный сертификат.
	der, err := x509.CreateCertificate(
		rand.Reader,
		template,
		template,
		&privateKey.PublicKey,
		privateKey,
	)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}

	// 4. Разбираем полученный сертификат.
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}

	// 5. Формируем TLS-сертификат для сервера.
	tlsCert := tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  privateKey,
		Leaf:        cert,
	}

	return tlsCert, cert
}

type tlsTestService struct {
	pb.UnimplementedWordCountServiceServer
}

func (s *tlsTestService) AcquireURL(
	ctx context.Context,
	req *pb.AcquireURLRequest,
) (*pb.AcquireURLResponse, error) {
	return &pb.AcquireURLResponse{
		Status: pb.AcquireURLStatus_ACQUIRE_URL_STATUS_COMPLETED,
	}, nil
}

func startTLSTestServer(
	t *testing.T,
) (string, *x509.Certificate) {
	t.Helper()

	// Генерируем сертификат сервера.
	tlsCert, cert := newTLSTestCertificate(t, 1)

	// Просим ОС выделить свободный порт.
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("create listener: %v", err)
	}

	// Создаём TLS credentials.
	creds := credentials.NewServerTLSFromCert(&tlsCert)

	// Создаём gRPC-сервер с TLS.
	grpcServer := grpc.NewServer(
		grpc.Creds(creds),
	)

	pb.RegisterWordCountServiceServer(
		grpcServer,
		&tlsTestService{},
	)

	// Запускаем сервер в отдельной goroutine.
	done := make(chan error, 1)

	go func() {
		done <- grpcServer.Serve(lis)
	}()

	// Гарантируем остановку сервера после теста.
	t.Cleanup(func() {
		grpcServer.Stop()

		err := <-done
		if err != nil && err != grpc.ErrServerStopped {
			t.Errorf("serve gRPC: %v", err)
		}

		_ = lis.Close()
	})

	return lis.Addr().String(), cert
}

func newTLSTestClientCredentials(
	cert *x509.Certificate,
) credentials.TransportCredentials {
	pool := x509.NewCertPool()

	pool.AddCert(cert)

	return credentials.NewClientTLSFromCert(pool, "")
}

func callTLSTestAcquireURL(
	t *testing.T,
	address string,
	creds credentials.TransportCredentials,
) (*pb.AcquireURLResponse, error) {
	t.Helper()

	conn, err := grpc.NewClient(
		address,
		grpc.WithTransportCredentials(creds),
	)
	if err != nil {
		t.Fatalf("create gRPC client: %v", err)
	}
	defer conn.Close()

	client := pb.NewWordCountServiceClient(conn)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	return client.AcquireURL(
		ctx,
		&pb.AcquireURLRequest{
			CrawlerId: "tls-test-crawler",
			Url:       "https://example.com/",
		},
	)
}

func TestTLSConnectionSuccess(t *testing.T) {
	address, cert := startTLSTestServer(t)

	creds := newTLSTestClientCredentials(cert)

	response, err := callTLSTestAcquireURL(
		t,
		address,
		creds,
	)
	if err != nil {
		t.Fatalf("AcquireURL failed: %v", err)
	}

	if response.GetStatus() != pb.AcquireURLStatus_ACQUIRE_URL_STATUS_COMPLETED {
		t.Fatalf(
			"expected COMPLETED, got %v",
			response.GetStatus(),
		)
	}
}

func TestTLSRejectsInsecureClient(t *testing.T) {
	address, cert := startTLSTestServer(t)

	// Сначала убеждаемся, что сервер работает.
	_, err := callTLSTestAcquireURL(
		t,
		address,
		newTLSTestClientCredentials(cert),
	)
	if err != nil {
		t.Fatalf("TLS control request failed: %v", err)
	}

	// Пробуем подключиться без TLS.
	_, err = callTLSTestAcquireURL(
		t,
		address,
		insecure.NewCredentials(),
	)

	if status.Code(err) != codes.Unavailable {
		t.Fatalf("expected Unavailable, got %v", err)
	}
}

func TestTLSRejectsUntrustedCertificate(t *testing.T) {
	address, cert := startTLSTestServer(t)

	// Проверяем работоспособность сервера.
	_, err := callTLSTestAcquireURL(
		t,
		address,
		newTLSTestClientCredentials(cert),
	)
	if err != nil {
		t.Fatalf("TLS control request failed: %v", err)
	}

	// Генерируем другой сертификат.
	_, untrustedCert := newTLSTestCertificate(t, 2)

	creds := newTLSTestClientCredentials(untrustedCert)

	// Подключаемся с неправильным сертификатом.
	_, err = callTLSTestAcquireURL(
		t,
		address,
		creds,
	)

	if status.Code(err) != codes.Unavailable {
		t.Fatalf("expected Unavailable, got %v", err)
	}

	if !strings.Contains(
		err.Error(),
		"certificate signed by unknown authority",
	) {
		t.Fatalf(
			"expected certificate verification error, got %v",
			err,
		)
	}
}
