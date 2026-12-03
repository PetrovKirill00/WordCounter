package crawler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// isRetryableRPCError определяет, имеет ли смысл
// повторить RPC после полученной ошибки.
func isRetryableRPCError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}

	switch status.Code(err) {
	case codes.Unavailable,
		codes.DeadlineExceeded,
		codes.Internal:
		return true

	default:
		return false
	}
}

// acquireURLWithRetry пытается получить аренду URL.
// При временных ошибках повторяет запрос с backoff.
func (c *Crawler) acquireURLWithRetry(
	ctx context.Context,
	rawURL string,
) (*pb.AcquireURLResponse, error) {
	request := &pb.AcquireURLRequest{
		CrawlerId: c.config.CrawlerID,
		Url:       rawURL,
	}

	start := time.Now()
	delay := acquireRetryInitialDelay

	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		acquireCtx, cancel := context.WithTimeout(
			ctx,
			acquireTimeout,
		)

		response, err := c.grpcClient.AcquireURL(
			acquireCtx,
			request,
		)

		cancel()

		if err == nil {
			if attempt > 1 {
				slog.Info(
					"AcquireURL recovered",
					"url", rawURL,
					"attempts", attempt,
					"duration", time.Since(start).Round(time.Millisecond),
				)
			}

			return response, nil
		}

		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		// При недоступности сервера повторяем
		// запрос неограниченное количество раз.
		unavailable := status.Code(err) == codes.Unavailable

		// Для остальных временных ошибок
		// сохраняем ограничение числа попыток.
		if !isRetryableRPCError(err) ||
			(!unavailable && attempt >= acquireMaxAttempts) {

			return nil, fmt.Errorf(
				"acquire URL after %d attempt(s): %w",
				attempt,
				err,
			)
		}

		slog.Warn(
			"AcquireURL retry",
			"url", rawURL,
			"attempt", attempt,
			"code", status.Code(err).String(),
			"error", err,
			"retry_in", delay,
		)

		select {
		case <-ctx.Done():
			return nil, ctx.Err()

		case <-time.After(delay):
		}

		// Exponential backoff с верхней границей.
		delay = min(delay*2, acquireRetryMaxDelay)
	}
}

// submitResultWithRetry отправляет результаты обработки
// страницы с повторными попытками при временных ошибках.
func (c *Crawler) submitResultWithRetry(
	ctx context.Context,
	request *pb.SubmitResultRequest,
) error {
	start := time.Now()
	delay := submitRetryInitialDelay

	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}

		// Отдельный таймаут для каждой попытки.
		submitCtx, cancel := context.WithTimeout(
			ctx,
			submitTimeout,
		)

		_, err := c.grpcClient.SubmitResult(
			submitCtx,
			request,
		)

		cancel()

		if err == nil {
			if attempt > 1 {
				slog.Info(
					"SubmitResult recovered",
					"url", request.GetUrl(),
					"attempts", attempt,
					"duration", time.Since(start).Round(time.Millisecond),
				)
			}

			return nil
		}

		if ctx.Err() != nil {
			return ctx.Err()
		}

		// Постоянные ошибки не повторяем.
		if !isRetryableRPCError(err) ||
			attempt >= submitMaxAttempts {
			return fmt.Errorf(
				"submit result after %d attempt(s): %w",
				attempt,
				err,
			)
		}

		slog.Warn(
			"SubmitResult retry",
			"url", request.GetUrl(),
			"attempt", attempt,
			"max_attempts", submitMaxAttempts,
			"code", status.Code(err).String(),
			"error", err,
			"retry_in", delay,
		)

		select {
		case <-ctx.Done():
			return ctx.Err()

		case <-time.After(delay):
		}

		delay *= 2
	}
}
