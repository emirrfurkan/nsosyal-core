package redisstore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// TokenBlacklist stores logged-out JWT IDs (`bl:{jti}`) until their original expiry.
type TokenBlacklist struct {
	rdb *redis.Client
}

func NewTokenBlacklist(client *Client) *TokenBlacklist {
	return &TokenBlacklist{rdb: client.Raw()}
}

func blacklistKey(jti string) string { return "bl:" + jti }

// Revoke adds a JWT ID to the blacklist for its remaining lifetime.
func (b *TokenBlacklist) Revoke(ctx context.Context, jti string, ttl time.Duration) error {
	if jti == "" || ttl <= 0 {
		return nil
	}
	if err := b.rdb.Set(ctx, blacklistKey(jti), "1", ttl).Err(); err != nil {
		return fmt.Errorf("redis blacklist revoke: %w", err)
	}
	return nil
}

// IsRevoked reports whether the given JWT ID has been blacklisted.
func (b *TokenBlacklist) IsRevoked(ctx context.Context, jti string) (bool, error) {
	if jti == "" {
		return false, nil
	}
	err := b.rdb.Get(ctx, blacklistKey(jti)).Err()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("redis blacklist check: %w", err)
	}
	return true, nil
}
