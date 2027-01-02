package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/emirrfurkan/nsosyal-core/internal/auth"
	"github.com/emirrfurkan/nsosyal-core/internal/config"
	"github.com/emirrfurkan/nsosyal-core/internal/handler"
	"github.com/emirrfurkan/nsosyal-core/internal/queue"
	"github.com/emirrfurkan/nsosyal-core/internal/repository"
	"github.com/emirrfurkan/nsosyal-core/internal/repository/redisstore"
	"github.com/emirrfurkan/nsosyal-core/internal/service"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("api stopped with error", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	// ctx is cancelled on SIGINT (Ctrl+C) or SIGTERM (docker stop).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := repository.NewPostgresPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	cbStore, err := repository.NewCouchbaseStore(ctx, repository.CouchbaseConfig{
		ConnStr:  cfg.CouchbaseConnStr,
		Username: cfg.CouchbaseUsername,
		Password: cfg.CouchbasePassword,
		Bucket:   cfg.CouchbaseBucket,
		Scope:    cfg.CouchbaseScope,
	})
	if err != nil {
		return err
	}
	defer func() { _ = cbStore.Close() }()

	rdbClient, err := redisstore.New(ctx, redisstore.Config{
		Addr:     cfg.RedisAddr,
		Password: cfg.RedisPassword,
		DB:       cfg.RedisDB,
	})
	if err != nil {
		return err
	}
	defer func() { _ = rdbClient.Close() }()

	// Manual constructor injection: repository -> service -> handler.
	userRepo := repository.NewPostgresUserRepository(pool)
	refreshRepo := repository.NewPostgresRefreshTokenRepository(pool)
	followRepo := repository.NewPostgresFollowRepository(pool)
	postRepo := repository.NewCouchbasePostRepository(cbStore)
	commentRepo := repository.NewCouchbaseCommentRepository(cbStore)

	cache := redisstore.NewCache(rdbClient, redisstore.CacheOptions{
		Enabled:     cfg.CacheEnabled,
		TTL:         5 * time.Minute,
		JitterMax:   30 * time.Second,
		NegativeTTL: 30 * time.Second,
	})
	likeRepo := redisstore.NewLikeRepository(rdbClient)
	feedRepo := redisstore.NewFeedRepository(rdbClient)
	trendingRepo := redisstore.NewTrendingRepository(rdbClient)
	blacklist := redisstore.NewTokenBlacklist(rdbClient)
	limiter := redisstore.NewSlidingWindowLimiter(rdbClient)
	producer := queue.NewProducer(rdbClient.Raw())
	tokenMgr := auth.NewTokenManager(cfg.JWTSecret, cfg.AccessTokenTTL)

	userSvc := service.NewUserService(userRepo, cfg.BcryptCost).WithCache(cache)
	authSvc := service.NewAuthService(userRepo, refreshRepo, tokenMgr, cfg.RefreshTokenTTL, cfg.BcryptCost).WithBlacklist(blacklist)
	followSvc := service.NewFollowService(followRepo, userRepo).WithCache(cache)
	feedSvc := service.NewFeedService(feedRepo, followRepo, postRepo, likeRepo)
	postSvc := service.NewPostService(postRepo, commentRepo, userRepo).WithCache(cache).WithLikes(likeRepo).WithPublisher(producer)

	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.ReleaseMode)
	}
	router := handler.NewRouter(
		handler.NewUserHandler(userSvc),
		handler.NewAuthHandler(authSvc, userSvc),
		handler.NewFollowHandler(followSvc),
		handler.NewPostHandler(postSvc),
		handler.NewHealthHandler(pool, cbStore, rdbClient),
		tokenMgr,
		handler.RouterOptions{
			Feed:             handler.NewFeedHandler(feedSvc),
			Trending:         handler.NewTrendingHandler(trendingRepo),
			Blacklist:        blacklist,
			Limiter:          limiter,
			RateLimitGeneral: cfg.RateLimitGeneral,
			RateLimitLogin:   cfg.RateLimitLogin,
			RateLimitWindow:  cfg.RateLimitWindow,
			EnablePprof:      cfg.EnablePprof,
		},
	)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		slog.Info("api listening", "addr", srv.Addr, "cache_enabled", cfg.CacheEnabled)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
		close(serverErr)
	}()

	select {
	case err := <-serverErr:
		return err
	case <-ctx.Done():
	}

	slog.Info("shutdown signal received, draining connections", "timeout", cfg.ShutdownTimeout)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	slog.Info("api stopped cleanly")
	return nil
}
