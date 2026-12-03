package crawler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// retryAfterAt определяет момент следующего разрешённого
// запроса с учётом Retry-After и минимальной задержки.
func retryAfterAt(
	now time.Time,
	retryAfter string,
	minDelay time.Duration,
) time.Time {
	retryAt := now.Add(minDelay)

	retryAfter = strings.TrimSpace(retryAfter)

	if retryAfter == "" {
		return retryAt
	}

	// 1. Пытаемся интерпретировать значение
	// как количество секунд.
	seconds, err := strconv.ParseUint(retryAfter, 10, 64)

	if err == nil {
		// Защищаем time.Duration от переполнения.
		if seconds > uint64((1<<63-1)/time.Second) {
			return now.Add(time.Duration(1<<63 - 1))
		}

		serverRetryAt := now.Add(
			time.Duration(seconds) * time.Second,
		)

		if serverRetryAt.After(retryAt) {
			return serverRetryAt
		}

		return retryAt
	}

	// Число может превышать даже диапазон uint64.
	if errors.Is(err, strconv.ErrRange) &&
		strings.Trim(retryAfter, "0123456789") == "" {
		return now.Add(time.Duration(1<<63 - 1))
	}

	// 2. Пытаемся интерпретировать значение
	// как абсолютную HTTP-дату.
	serverRetryAt, err := http.ParseTime(retryAfter)

	if err == nil && serverRetryAt.After(retryAt) {
		return serverRetryAt
	}

	return retryAt
}
