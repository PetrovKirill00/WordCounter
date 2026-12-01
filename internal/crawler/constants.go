package crawler

import "time"

const (
	// HTTP: таймауты включают ожидание
	// разрешения Rate Limiter.
	seedTimeout      = 20 * time.Second
	fetchTimeout     = 20 * time.Second
	maxPageSize      = 1024 * 1024 // 1 MiB
	httpRequestBurst = 1

	// Повторное получение начального URL.
	seedErrorDelay     = 5 * time.Second
	duplicateSeedDelay = 1 * time.Second

	// Таймауты RPC-запросов к центральному серверу.
	acquireTimeout = 5 * time.Second
	submitTimeout  = 5 * time.Second
)
