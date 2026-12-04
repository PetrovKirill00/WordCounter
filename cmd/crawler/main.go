package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"

	"github.com/PetrovKirill00/WordCounter/internal/auth"
	"github.com/PetrovKirill00/WordCounter/internal/crawler"
	"github.com/PetrovKirill00/WordCounter/internal/logging"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

const (
	defaultServerAddr       = "127.0.0.1:50051"
	defaultTLSCert          = "certs/server.crt"
	defaultMaxFrontier      = 10000
	defaultMaxURLsPerOrigin = 100
	defaultMaxSeen          = 100000
	defaultSeedEndpoint     = "https://en.wikipedia.org/w/api.php"
	defaultUserAgent        = "WordCount kosyanip@gmail.com"

	defaultHTTPRequestInterval = 5 * time.Second
	defaultMaxPages            = 0
	defaultMaxDuration         = 0 * time.Second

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
	if err := run(); err != nil {
		slog.Error(
			"crawler failed",
			"error", err,
		)

		os.Exit(1)
	}
}

func run() error {
	id := flag.String("id", "", "crawler id")
	server := flag.String("server", defaultServerAddr, "server address")
	tlsCert := flag.String("tls-cert", defaultTLSCert, "tls certificate")

	maxFrontier := flag.Int("max-frontier", defaultMaxFrontier, "maximum frontier size")
	maxURLsPerOrigin := flag.Int("max-urls-per-origin", defaultMaxURLsPerOrigin, "maximum queued URLs per origin")
	maxSeen := flag.Int("max-seen", defaultMaxSeen, "hashset size")

	seedEndpoint := flag.String("seed-endpoint", defaultSeedEndpoint, "seed provider")
	userAgent := flag.String("user-agent", defaultUserAgent, "user agent")

	tokenFile := flag.String("token-file", "", "path to crawler token file")

	maxPages := flag.Int("max-pages", defaultMaxPages, "maximum page attempts (0 = unlimited)")

	maxDuration := flag.Duration("max-duration", defaultMaxDuration, "maximum crawl duration (0 = unlimited)")

	requestDelay := flag.Duration("request-delay", defaultHTTPRequestInterval, "minimum interval between HTTP requests")

	logLevel := flag.String("log-level", "info", "logging level: debug, info, warn, error")

	flag.Parse()

	if err := logging.Init(*logLevel); err != nil {
		return fmt.Errorf("initialize logging: %w", err)
	}

	if !validUserAgent(*userAgent) {
		return errors.New(
			"user-agent must start with " + robotsProductToken,
		)
	}

	if *id == "" {
		return errors.New("crawler id is empty")
	}

	if *tokenFile == "" {
		return errors.New("token file must be specified")
	}

	if *maxURLsPerOrigin <= 0 {
		return errors.New("max-urls-per-origin must be positive")
	}
	if *maxPages < 0 {
		return errors.New("max-pages must not be negative")
	}

	if *maxDuration < 0 {
		return errors.New("max-duration must not be negative")
	}

	if *requestDelay <= 0 {
		return errors.New("request-delay must be positive")
	}

	slog.SetDefault(
		slog.Default().With("crawler_id", *id),
	)

	data, err := os.ReadFile(*tokenFile)
	if err != nil {
		return fmt.Errorf("read token file: %w", err)
	}

	token := strings.TrimSpace(string(data))

	tokenCredentials, err := auth.NewTokenCredentials(token)
	if err != nil {
		return fmt.Errorf("create token credentials: %w", err)
	}

	config := crawler.Config{
		CrawlerID:        *id,
		MaxFrontier:      *maxFrontier,
		MaxURLsPerOrigin: *maxURLsPerOrigin,
		MaxSeen:          *maxSeen,
		MaxPages:         *maxPages,
	}

	cred, err := credentials.NewClientTLSFromFile(
		*tlsCert,
		"",
	)
	if err != nil {
		return fmt.Errorf("load TLS credentials: %w", err)
	}

	conn, err := grpc.NewClient(
		*server,
		grpc.WithTransportCredentials(cred),
		grpc.WithPerRPCCredentials(tokenCredentials),
	)
	if err != nil {
		return fmt.Errorf("create gRPC client: %w", err)
	}
	defer conn.Close()

	grpcClient := pb.NewWordCountServiceClient(conn)

	transport, err := crawler.NewRateLimitedTransport(
		*requestDelay,
		*userAgent,
	)
	if err != nil {
		return fmt.Errorf("create HTTP transport: %w", err)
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

	// При необходимости ограничиваем время обхода.
	runCtx := ctx

	if *maxDuration > 0 {
		var cancel context.CancelFunc

		runCtx, cancel = context.WithTimeout(
			ctx,
			*maxDuration,
		)
		defer cancel()
	}

	slog.Info(
		"crawler started",
		"server", *server,
		"max_pages", *maxPages,
		"max_duration", *maxDuration,
		"request_delay", *requestDelay,
		"max_frontier", *maxFrontier,
		"max_urls_per_origin", *maxURLsPerOrigin,
		"max_seen", *maxSeen,
		"log_level", *logLevel,
	)

	start := time.Now()

	err = c.Run(runCtx)

	switch {
	case err == nil:
		// Штатное завершение Run().

	case errors.Is(err, context.Canceled):
		slog.Info("crawler interrupted")

	case errors.Is(err, context.DeadlineExceeded):
		slog.Info("crawl duration limit reached")

	default:
		return fmt.Errorf("run crawler: %w", err)
	}

	slog.Info(
		"crawler stopped",
		"uptime", time.Since(start).Round(time.Second),
	)

	return nil
}
