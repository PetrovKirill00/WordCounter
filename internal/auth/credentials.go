package auth

import (
	"context"
	"encoding/hex"
	"fmt"

	"google.golang.org/grpc/credentials"
)

type TokenCredentials struct {
	token string
}

var _ credentials.PerRPCCredentials = (*TokenCredentials)(nil)

func NewTokenCredentials(token string) (*TokenCredentials, error) {
	if len(token) != 64 {
		return nil, fmt.Errorf("invalid token length")
	}

	if _, err := hex.DecodeString(token); err != nil {
		return nil, fmt.Errorf("invalid token format")
	}

	return &TokenCredentials{
		token: token,
	}, nil
}

func (c *TokenCredentials) GetRequestMetadata(
	ctx context.Context,
	uri ...string,
) (map[string]string, error) {
	return map[string]string{
		"authorization": "Bearer " + c.token,
	}, nil
}

func (c *TokenCredentials) RequireTransportSecurity() bool {
	return true
}
