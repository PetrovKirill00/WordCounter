package auth

import (
	"context"
	"log/slog"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type crawlerRequest interface {
	GetCrawlerId() string
}

func (a *Authenticator) UnaryInterceptor(
	ctx context.Context,
	req any,
	info *grpc.UnaryServerInfo,
	handler grpc.UnaryHandler,
) (any, error) {
	reject := func(
		code codes.Code,
		reason string,
	) (any, error) {
		slog.Warn(
			"authentication rejected",
			"reason", reason,
		)

		return nil, status.Error(code, reason)
	}

	// 1. Получаем metadata входящего RPC.
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return reject(
			codes.Unauthenticated,
			"missing metadata",
		)
	}

	// 2. Получаем заголовок authorization.
	values := md.Get(authorizationKey)

	if len(values) != 1 {
		return reject(
			codes.Unauthenticated,
			"invalid authorization metadata",
		)
	}

	// 3. Извлекаем токен.
	token, ok := strings.CutPrefix(
		values[0],
		bearerPrefix,
	)

	if !ok || token == "" {
		return reject(
			codes.Unauthenticated,
			"invalid authorization format",
		)
	}

	// 4. Получаем CrawlerID из protobuf-запроса.
	crawlerReq, ok := req.(crawlerRequest)
	if !ok {
		return reject(
			codes.PermissionDenied,
			"unsupported request type",
		)
	}

	crawlerID := crawlerReq.GetCrawlerId()

	// 5. Проверяем токен.
	if !a.Authenticate(crawlerID, token) {
		loggedID := crawlerID

		if !crawlerIDPattern.MatchString(crawlerID) {
			loggedID = "<invalid>"
		}

		slog.Warn(
			"authentication rejected",
			"claimed_crawler_id", loggedID,
			"reason", "invalid crawler credentials",
		)

		return nil, status.Error(
			codes.Unauthenticated,
			"invalid crawler credentials",
		)
	}

	// 6. Передаём управление настоящему RPC.
	return handler(ctx, req)
}
