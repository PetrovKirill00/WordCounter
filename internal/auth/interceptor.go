package auth

import (
	"context"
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
	// 1. Получаем metadata входящего RPC.
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return nil, status.Error(
			codes.Unauthenticated,
			"missing metadata",
		)
	}

	// 2. Получаем заголовок authorization.
	values := md.Get(authorizationKey)

	if len(values) != 1 {
		return nil, status.Error(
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
		return nil, status.Error(
			codes.Unauthenticated,
			"invalid authorization format",
		)
	}

	// 4. Получаем CrawlerID из protobuf-запроса.
	crawlerReq, ok := req.(crawlerRequest)
	if !ok {
		return nil, status.Error(
			codes.PermissionDenied,
			"unsupported request type",
		)
	}

	crawlerID := crawlerReq.GetCrawlerId()

	// 5. Проверяем токен.
	if !a.Authenticate(crawlerID, token) {
		return nil, status.Error(
			codes.Unauthenticated,
			"invalid crawler credentials",
		)
	}

	// 6. Передаём управление настоящему RPC.
	return handler(ctx, req)
}
