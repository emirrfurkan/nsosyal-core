package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/emirrfurkan/nsosyal-core/internal/queue"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
	"github.com/emirrfurkan/nsosyal-core/internal/repository/redisstore"
	"github.com/emirrfurkan/nsosyal-core/internal/service"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("worker stopped with error", "err", err)
		os.Exit(1)
	}
}

func run() error {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	redisAddr := envOr("REDIS_ADDR", "localhost:6379")
	redisPass := os.Getenv("REDIS_PASSWORD")
	concurrency := envInt("WORKER_CONCURRENCY", 4)
	claimIdle := envDuration("WORKER_CLAIM_IDLE", queue.DefaultClaimIdle)
	claimInterval := envDuration("WORKER_CLAIM_INTERVAL", 15*time.Second)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := repository.NewPostgresPool(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	rdbClient, err := redisstore.New(ctx, redisstore.Config{
		Addr:     redisAddr,
		Password: redisPass,
	})
	if err != nil {
		return err
	}
	defer func() { _ = rdbClient.Close() }()

	followRepo := repository.NewPostgresFollowRepository(pool)
	feedRepo := redisstore.NewFeedRepository(rdbClient)
	trendingRepo := redisstore.NewTrendingRepository(rdbClient)
	feedSvc := service.NewFeedService(feedRepo, followRepo, nil, nil)

	processor := queue.NewPostCreatedProcessor(rdbClient.Raw(), feedSvc, trendingRepo)
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "worker"
	}

	consumer := queue.NewConsumer(rdbClient.Raw(), processor, queue.ConsumerOptions{
		ConsumerPrefix: hostname,
		Concurrency:    concurrency,
		ClaimIdle:      claimIdle,
		ClaimInterval:  claimInterval,
		MaxRetries:     queue.DefaultMaxRetries,
	})

	slog.Info("feed worker started",
		"group", queue.ConsumerGroupFeed,
		"stream", queue.StreamPostCreated,
		"concurrency", concurrency,
		"claim_idle", claimIdle,
	)
	return consumer.Run(ctx)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return fallback
}
