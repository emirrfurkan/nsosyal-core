package queue

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
	"github.com/emirrfurkan/nsosyal-core/internal/repository/redisstore"
)

type fakeFanOut struct {
	mu      sync.Mutex
	calls   int
	lastID  string
	failErr error
}

func (f *fakeFanOut) FanOutPost(_ context.Context, postID, _ string, _ int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.lastID = postID
	return f.failErr
}

func newQueueRedis(t *testing.T) (*redis.Client, *redisstore.Client, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb, redisstore.NewFromClient(rdb), mr
}

func TestProducerConsumerAndGracefulShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	rdb, rc, _ := newQueueRedis(t)

	fanOut := &fakeFanOut{}
	trending := redisstore.NewTrendingRepository(rc)
	proc := NewPostCreatedProcessor(rdb, fanOut, trending)

	// Wrap handler to simulate an in-flight message during shutdown
	started := make(chan struct{})
	var finished atomic.Bool
	wrapped := handlerFunc(func(hctx context.Context, msgID string, evt PostCreatedEvent) error {
		close(started)
		time.Sleep(60 * time.Millisecond)
		err := proc.HandlePostCreated(hctx, msgID, evt)
		finished.Store(true)
		return err
	})

	consumer := NewConsumer(rdb, wrapped, ConsumerOptions{
		Concurrency:   2,
		BlockTimeout:  50 * time.Millisecond,
		ClaimIdle:     time.Second,
		ClaimInterval: time.Second,
	})
	if err := consumer.EnsureGroup(ctx); err != nil {
		t.Fatal(err)
	}

	producer := NewProducer(rdb)
	post := &model.Post{
		ID:        uuid.NewString(),
		AuthorID:  uuid.NewString(),
		Text:      "Async #go #streams",
		Hashtags:  []string{"go", "streams"},
		CreatedAt: time.Now().UTC(),
	}
	if err := producer.PublishPostCreated(ctx, post); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() { done <- consumer.Run(ctx) }()

	// Cancel context while the worker is mid-processing -> graceful shutdown must wait for it!
	<-started
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("consumer did not shut down cleanly")
	}

	if !finished.Load() {
		t.Fatal("in-flight message was aborted instead of finishing during graceful shutdown")
	}
	tags, err := trending.TopHashtags(context.Background(), 24, 10)
	if err != nil || len(tags) != 2 {
		t.Fatalf("expected 2 trending tags, got %+v err=%v", tags, err)
	}
}

func TestWorkerCrashRecoveryIdempotency(t *testing.T) {
	ctx := context.Background()
	rdb, rc, _ := newQueueRedis(t)

	fanOut := &fakeFanOut{}
	trending := redisstore.NewTrendingRepository(rc)
	proc := NewPostCreatedProcessor(rdb, fanOut, trending)
	consumer := NewConsumer(rdb, proc, ConsumerOptions{
		Concurrency: 1,
		ClaimIdle:   time.Millisecond,
	})
	if err := consumer.EnsureGroup(ctx); err != nil {
		t.Fatal(err)
	}

	post := &model.Post{
		ID:        uuid.NewString(),
		AuthorID:  uuid.NewString(),
		Text:      "Crash test #resilient",
		Hashtags:  []string{"resilient"},
		CreatedAt: time.Now().UTC(),
	}
	if err := NewProducer(rdb).PublishPostCreated(ctx, post); err != nil {
		t.Fatal(err)
	}

	// Worker-1 reads the message, executes HandlePostCreated (fan-out + trending + SETNX),
	// and crashes BEFORE calling XACK (message remains pending!).
	streams, err := rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group:    ConsumerGroupFeed,
		Consumer: "crashed-worker",
		Streams:  []string{StreamPostCreated, ">"},
		Count:    1,
	}).Result()
	if err != nil || len(streams) == 0 || len(streams[0].Messages) != 1 {
		t.Fatalf("read failed: %v", err)
	}
	msg := streams[0].Messages[0]
	evt, err := decodeEvent(msg.Values)
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.HandlePostCreated(ctx, msg.ID, evt); err != nil {
		t.Fatal(err)
	}

	// Worker-2 restarts and reprocesses the exact same pending message (without XACK from worker-1).
	consumer.processMessage(msg)

	// Verify: fan-out ran twice (idempotent ZADD), trending hashtag counted ONCE (not doubled!), and pending is now 0!
	if fanOut.calls != 2 {
		t.Fatalf("expected fanOut to run twice safely, got %d", fanOut.calls)
	}
	tags, err := trending.TopHashtags(ctx, 24, 10)
	if err != nil || len(tags) != 1 || tags[0].Tag != "resilient" || tags[0].Count != 1 {
		t.Fatalf("expected hashtag count=1 (no double counting), got %+v err=%v", tags, err)
	}
	pending, err := rdb.XPending(ctx, StreamPostCreated, ConsumerGroupFeed).Result()
	if err != nil || pending.Count != 0 {
		t.Fatalf("expected 0 pending after recovery XACK, got %+v err=%v", pending, err)
	}
}

func TestDeadLetterAfterMaxRetries(t *testing.T) {
	ctx := context.Background()
	rdb, _, _ := newQueueRedis(t)

	alwaysFail := handlerFunc(func(context.Context, string, PostCreatedEvent) error {
		return errors.New("downstream unavailable")
	})
	consumer := NewConsumer(rdb, alwaysFail, ConsumerOptions{
		MaxRetries: 5,
	})
	if err := consumer.EnsureGroup(ctx); err != nil {
		t.Fatal(err)
	}

	post := &model.Post{
		ID:        uuid.NewString(),
		AuthorID:  uuid.NewString(),
		Hashtags:  []string{"fail"},
		CreatedAt: time.Now().UTC(),
	}
	if err := NewProducer(rdb).PublishPostCreated(ctx, post); err != nil {
		t.Fatal(err)
	}

	streams, err := rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group:    ConsumerGroupFeed,
		Consumer: "w1",
		Streams:  []string{StreamPostCreated, ">"},
		Count:    1,
	}).Result()
	if err != nil {
		t.Fatal(err)
	}
	msg := streams[0].Messages[0]

	// 4 failures keep message out of dead-letter; 5th moves it to stream:dead_letter and XACKs.
	for attempt := 1; attempt <= 4; attempt++ {
		consumer.processMessage(msg)
		dlLen, _ := rdb.XLen(ctx, StreamDeadLetter).Result()
		if dlLen != 0 {
			t.Fatalf("moved to dead-letter too early on attempt %d", attempt)
		}
	}
	consumer.processMessage(msg)

	dlMsgs, err := rdb.XRange(ctx, StreamDeadLetter, "-", "+").Result()
	if err != nil || len(dlMsgs) != 1 {
		t.Fatalf("expected 1 message in dead-letter after 5 retries, got %d err=%v", len(dlMsgs), err)
	}
	if dlMsgs[0].Values["originalId"] != msg.ID || dlMsgs[0].Values["attempts"] != "5" {
		t.Fatalf("unexpected dead-letter payload: %+v", dlMsgs[0].Values)
	}
	pending, _ := rdb.XPending(ctx, StreamPostCreated, ConsumerGroupFeed).Result()
	if pending.Count != 0 {
		t.Fatalf("dead-lettered message must be XACK'd, pending=%d", pending.Count)
	}
}

type handlerFunc func(ctx context.Context, msgID string, evt PostCreatedEvent) error

func (f handlerFunc) HandlePostCreated(ctx context.Context, msgID string, evt PostCreatedEvent) error {
	return f(ctx, msgID, evt)
}
