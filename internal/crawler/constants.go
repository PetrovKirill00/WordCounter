package crawler

import "time"

const (
	// HTTP: таймауты включают ожидание
	// разрешения Rate Limiter.
	seedTimeout       = 20 * time.Second
	fetchTimeout      = 20 * time.Second
	maxPageSize       = 1024 * 1024 // 1 MiB
	httpRequestBurst  = 1
	httpRetryMinDelay = 5 * time.Minute

	// Повторное получение начального URL.
	seedErrorDelay     = 5 * time.Second
	duplicateSeedDelay = 1 * time.Second

	// Таймауты RPC-запросов к центральному серверу.
	acquireTimeout = 5 * time.Second
	submitTimeout  = 5 * time.Second

	robotsCacheTTL = 24 * time.Hour
	robotsErrorTTL = 5 * time.Minute
	robotsTimeout  = 20 * time.Second
	robotsMaxSize  = 512 * 1024

	maxRedirectRequests = 10

	maxPreAcquireWait       = 2 * time.Minute
	defaultMaxURLsPerOrigin = 100

	maxRobotsEntries  = 1000
	maxTrackedOrigins = 1000

	httpDialTimeout = 20 * time.Second

	acquireMaxAttempts       = 4
	acquireRetryInitialDelay = time.Second
	acquireRetryMaxDelay     = 30 * time.Second

	submitMaxAttempts       = 3
	submitRetryInitialDelay = time.Second
)
