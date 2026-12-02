package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"

	"github.com/PetrovKirill00/WordCounter/internal/auth"
	"github.com/PetrovKirill00/WordCounter/internal/crawler"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

const (
	defaultServerAddr   = "127.0.0.1:50051"
	defaultTLSCert      = "certs/server.crt"
	defaultMaxFrontier  = 10000
	defaultMaxSeen      = 100000
	defaultSeedEndpoint = "https://en.wikipedia.org/w/api.php"
	defaultUserAgent    = "WordCount kosyanip@gmail.com"

	defaultHTTPRequestInterval = 5 * time.Second

	robotsProductToken = "WordCount"
)

func validUserAgent(userAgent string) bool {
	if strings.ContainsAny(userAgent, "\r\n") {
		return false
	}

	fields := strings.Fields(userAgent)

	if len(fields) == 0 {
		return false
	}

	product, version, hasVersion := strings.Cut(
		fields[0],
		"/",
	)

	if hasVersion &&
		(version == "" || strings.Contains(version, "/")) {
		return false
	}

	return strings.EqualFold(
		product,
		robotsProductToken,
	)
}

func main() {
	id := flag.String("id", "", "crawler id")
	server := flag.String("server", defaultServerAddr, "server address")
	tlsCert := flag.String("tls-cert", defaultTLSCert, "tls certificate")

	maxFrontier := flag.Int("max-frontier", defaultMaxFrontier, "maximum frontier size")
	maxSeen := flag.Int("max-seen", defaultMaxSeen, "hashset size")

	seedEndpoint := flag.String("seed-endpoint", defaultSeedEndpoint, "seed provider")
	userAgent := flag.String("user-agent", defaultUserAgent, "user agent")

	tokenFile := flag.String("token-file", "", "path to crawler token file")

	flag.Parse()

	if !validUserAgent(*userAgent) {
		log.Fatal("user-agent must start with " + robotsProductToken)
	}

	if *id == "" {
		log.Fatal("crawler id is empty")
	}

	if *tokenFile == "" {
		log.Fatal("token file must be specified")
	}

	data, err := os.ReadFile(*tokenFile)
	if err != nil {
		log.Fatalf("read token file: %v", err)
	}

	token := strings.TrimSpace(string(data))

	tokenCredentials, err := auth.NewTokenCredentials(token)
	if err != nil {
		log.Fatalf("create token credentials: %v", err)
	}

	config := crawler.Config{
		CrawlerID:   *id,
		MaxFrontier: *maxFrontier,
		MaxSeen:     *maxSeen,
	}

	cred, err := credentials.NewClientTLSFromFile(
		*tlsCert,
		"",
	)
	if err != nil {
		log.Fatalf("load TLS credentials: %v", err)
	}

	conn, err := grpc.NewClient(
		*server,
		grpc.WithTransportCredentials(cred),
		grpc.WithPerRPCCredentials(tokenCredentials),
	)
	if err != nil {
		log.Fatalf("create gRPC client %v", err)
	}
	defer conn.Close()

	grpcClient := pb.NewWordCountServiceClient(conn)

	transport, err := crawler.NewRateLimitedTransport(
		defaultHTTPRequestInterval,
		*userAgent,
	)
	if err != nil {
		log.Fatalf("create HTTP transport: %v", err)
	}

	serviceHTTPClient := &http.Client{
		Transport: transport,
	}

	seedProvider := crawler.NewWikipediaSeedProvider(
		serviceHTTPClient,
		*seedEndpoint,
		*userAgent,
	)

	robotsCache := crawler.NewRobotsCache(
		serviceHTTPClient,
		robotsProductToken,
	)

	robotsCache.SetCrawlDelayHandler(transport.SetCrawlDelay)

	// HTTP-клиент для скачивания веб-страниц.
	pageHTTPClient := &http.Client{
		Transport: transport,
		CheckRedirect: crawler.RobotsRedirectPolicy(
			robotsCache,
		),
	}

	c := crawler.New(
		config,
		grpcClient,
		pageHTTPClient,
		seedProvider,
		robotsCache,
	)

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
	)
	defer stop()

	log.Printf("crawler %q launched, server: %s", *id, *server)
	err = c.Run(ctx)
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Printf("error is not context.Canceled: %q", err)
		return
	}

	log.Println("crawler stopped")
}
