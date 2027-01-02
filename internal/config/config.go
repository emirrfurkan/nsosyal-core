package config

import (
	"errors"
	"os"
	"strconv"
	"time"
)

const (
	minJWTSecretLen     = 32
	defaultAccessTTL    = 15 * time.Minute
	defaultRefreshTTL   = 14 * 24 * time.Hour // 14 days
	minRefreshTTL       = 24 * time.Hour
	maxRefreshTTL       = 30 * 24 * time.Hour
	defaultBcryptCost   = 12
	minConfigBcryptCost = 10
	maxConfigBcryptCost = 14
)

// Config holds runtime configuration read from environment variables.
type Config struct {
	Port              string
	DatabaseURL       string
	ShutdownTimeout   time.Duration
	JWTSecret         string
	AccessTokenTTL    time.Duration
	RefreshTokenTTL   time.Duration
	BcryptCost        int
	CouchbaseConnStr  string
	CouchbaseUsername string
	CouchbasePassword string
	CouchbaseBucket   string
	CouchbaseScope    string
	RedisAddr         string
	RedisPassword     string
	RedisDB           int
	CacheEnabled      bool
	RateLimitGeneral  int
	RateLimitLogin    int
	RateLimitWindow   time.Duration
	EnablePprof       bool
}

// Load reads configuration from the environment and applies defaults.
func Load() (*Config, error) {
	cfg := &Config{
		Port:              getEnv("PORT", "8080"),
		DatabaseURL:       os.Getenv("DATABASE_URL"),
		ShutdownTimeout:   10 * time.Second,
		JWTSecret:         os.Getenv("JWT_SECRET"),
		AccessTokenTTL:    defaultAccessTTL,
		RefreshTokenTTL:   defaultRefreshTTL,
		BcryptCost:        defaultBcryptCost,
		CouchbaseConnStr:  getEnv("COUCHBASE_CONN_STR", "couchbase://localhost"),
		CouchbaseUsername: getEnv("COUCHBASE_USERNAME", "Administrator"),
		CouchbasePassword: getEnv("COUCHBASE_PASSWORD", "password"),
		CouchbaseBucket:   getEnv("COUCHBASE_BUCKET", "nsosyal"),
		CouchbaseScope:    getEnv("COUCHBASE_SCOPE", "app"),
		RedisAddr:         getEnv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:     os.Getenv("REDIS_PASSWORD"),
		RedisDB:           0,
		CacheEnabled:      true,
		RateLimitGeneral:  120,
		RateLimitLogin:    10,
		RateLimitWindow:   time.Minute,
	}

	if v := os.Getenv("SHUTDOWN_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return nil, errors.New("SHUTDOWN_TIMEOUT must be a positive duration like 10s")
		}
		cfg.ShutdownTimeout = d
	}

	if v := os.Getenv("ACCESS_TOKEN_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return nil, errors.New("ACCESS_TOKEN_TTL must be a positive duration like 15m")
		}
		cfg.AccessTokenTTL = d
	}

	if v := os.Getenv("REFRESH_TOKEN_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < minRefreshTTL || d > maxRefreshTTL {
			return nil, errors.New("REFRESH_TOKEN_TTL must be a duration between 24h and 720h")
		}
		cfg.RefreshTokenTTL = d
	}

	if v := os.Getenv("BCRYPT_COST"); v != "" {
		c, err := strconv.Atoi(v)
		if err != nil || c < minConfigBcryptCost || c > maxConfigBcryptCost {
			return nil, errors.New("BCRYPT_COST must be an integer between 10 and 14")
		}
		cfg.BcryptCost = c
	}

	if v := os.Getenv("REDIS_DB"); v != "" {
		db, err := strconv.Atoi(v)
		if err != nil || db < 0 {
			return nil, errors.New("REDIS_DB must be a non-negative integer")
		}
		cfg.RedisDB = db
	}

	if v := os.Getenv("CACHE_ENABLED"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, errors.New("CACHE_ENABLED must be true or false")
		}
		cfg.CacheEnabled = b
	}

	if v := os.Getenv("RATE_LIMIT_GENERAL"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return nil, errors.New("RATE_LIMIT_GENERAL must be a positive integer")
		}
		cfg.RateLimitGeneral = n
	}

	if v := os.Getenv("RATE_LIMIT_LOGIN"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return nil, errors.New("RATE_LIMIT_LOGIN must be a positive integer")
		}
		cfg.RateLimitLogin = n
	}

	if v := os.Getenv("RATE_LIMIT_WINDOW"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return nil, errors.New("RATE_LIMIT_WINDOW must be a positive duration like 1m")
		}
		cfg.RateLimitWindow = d
	}

	if v := os.Getenv("ENABLE_PPROF"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, errors.New("ENABLE_PPROF must be true or false")
		}
		cfg.EnablePprof = b
	}

	if cfg.DatabaseURL == "" {
		return nil, errors.New("DATABASE_URL is required")
	}
	if len(cfg.JWTSecret) < minJWTSecretLen {
		return nil, errors.New("JWT_SECRET is required and must be at least 32 characters")
	}
	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
