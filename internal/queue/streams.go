package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/emirrfurkan/nsosyal-core/internal/model"
)

const (
	StreamPostCreated   = "stream:post_created"
	StreamDeadLetter    = "stream:dead_letter"
	ConsumerGroupFeed   = "feed-workers"
	DefaultMaxRetries   = 5
	DefaultClaimIdle    = 60 * time.Second
	DefaultProcessedTTL = 24 * time.Hour
)

// PostCreatedEvent is the message payload written to `stream:post_created`.
type PostCreatedEvent struct {
	PostID      string   `json:"postId"`
	AuthorID    string   `json:"authorId"`
	Hashtags    []string `json:"hashtags"`
	CreatedAtMs int64    `json:"createdAtMs"`
}

// Producer appends post-created events to Redis Streams (`XADD`).
// It implements service.PostPublisher so POST /api/v1/posts returns 201 immediately.
type Producer struct {
	rdb    *redis.Client
	stream string
}

func NewProducer(rdb *redis.Client) *Producer {
	return &Producer{rdb: rdb, stream: StreamPostCreated}
}

func (p *Producer) PublishPostCreated(ctx context.Context, post *model.Post) error {
	tagsJSON, err := json.Marshal(post.Hashtags)
	if err != nil {
		return fmt.Errorf("marshal hashtags: %w", err)
	}
	_, err = p.rdb.XAdd(ctx, &redis.XAddArgs{
		Stream: p.stream,
		MaxLen: 100_000,
		Approx: true,
		Values: map[string]any{
			"postId":      post.ID,
			"authorId":    post.AuthorID,
			"hashtags":    string(tagsJSON),
			"createdAtMs": strconv.FormatInt(post.CreatedAt.UTC().UnixMilli(), 10),
		},
	}).Result()
	if err != nil {
		return fmt.Errorf("redis xadd %s: %w", p.stream, err)
	}
	return nil
}

// MessageHandler processes a single decoded PostCreatedEvent.
type MessageHandler interface {
	HandlePostCreated(ctx context.Context, msgID string, evt PostCreatedEvent) error
}

// ConsumerOptions tunes the Redis Streams consumer group worker pool.
type ConsumerOptions struct {
	Stream           string
	DeadLetterStream string
	Group            string
	ConsumerPrefix   string
	Concurrency      int
	BlockTimeout     time.Duration
	ClaimIdle        time.Duration
	ClaimInterval    time.Duration
	MaxRetries       int
	InFlightTimeout  time.Duration
}

func (o *ConsumerOptions) applyDefaults() {
	if o.Stream == "" {
		o.Stream = StreamPostCreated
	}
	if o.DeadLetterStream == "" {
		o.DeadLetterStream = StreamDeadLetter
	}
	if o.Group == "" {
		o.Group = ConsumerGroupFeed
	}
	if o.ConsumerPrefix == "" {
		o.ConsumerPrefix = "worker"
	}
	if o.Concurrency <= 0 {
		o.Concurrency = 4
	}
	if o.BlockTimeout <= 0 {
		o.BlockTimeout = 2 * time.Second
	}
	if o.ClaimIdle <= 0 {
		o.ClaimIdle = DefaultClaimIdle
	}
	if o.ClaimInterval <= 0 {
		o.ClaimInterval = 15 * time.Second
	}
	if o.MaxRetries <= 0 {
		o.MaxRetries = DefaultMaxRetries
	}
	if o.InFlightTimeout <= 0 {
		o.InFlightTimeout = 15 * time.Second
	}
}

// Consumer reads from a Redis Stream consumer group using an N-goroutine worker pool,
// reclaims idle pending messages via XAUTOCLAIM, moves poisoned messages to dead-letter
// after MaxRetries attempts, and shuts down gracefully via WaitGroup.
type Consumer struct {
	rdb     *redis.Client
	handler MessageHandler
	opts    ConsumerOptions
}

func NewConsumer(rdb *redis.Client, handler MessageHandler, opts ConsumerOptions) *Consumer {
	opts.applyDefaults()
	return &Consumer{rdb: rdb, handler: handler, opts: opts}
}

// EnsureGroup creates the consumer group (and stream if missing), ignoring BUSYGROUP.
func (c *Consumer) EnsureGroup(ctx context.Context) error {
	err := c.rdb.XGroupCreateMkStream(ctx, c.opts.Stream, c.opts.Group, "0").Err()
	if err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		return fmt.Errorf("xgroup create %s/%s: %w", c.opts.Stream, c.opts.Group, err)
	}
	return nil
}

// Run starts the worker goroutines and reclaim loop, blocking until ctx is cancelled
// and every in-flight message finishes cleanly.
func (c *Consumer) Run(ctx context.Context) error {
	if err := c.EnsureGroup(ctx); err != nil {
		return err
	}

	var wg sync.WaitGroup
	for i := 1; i <= c.opts.Concurrency; i++ {
		name := fmt.Sprintf("%s-%d", c.opts.ConsumerPrefix, i)
		wg.Add(1)
		go func(consumerName string) {
			defer wg.Done()
			c.workerLoop(ctx, consumerName)
		}(name)
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		c.reclaimLoop(ctx, c.opts.ConsumerPrefix+"-reclaimer")
	}()

	<-ctx.Done()
	slog.Info("worker shutdown initiated; waiting for in-flight messages")
	wg.Wait()
	slog.Info("all worker goroutines stopped cleanly")
	return nil
}

func (c *Consumer) workerLoop(ctx context.Context, consumerName string) {
	for {
		if ctx.Err() != nil {
			return
		}
		streams, err := c.rdb.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group:    c.opts.Group,
			Consumer: consumerName,
			Streams:  []string{c.opts.Stream, ">"},
			Count:    10,
			Block:    c.opts.BlockTimeout,
		}).Result()
		if err != nil {
			if errors.Is(err, redis.Nil) || ctx.Err() != nil {
				continue
			}
			slog.Warn("xreadgroup error", "consumer", consumerName, "err", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}

		for _, s := range streams {
			for _, msg := range s.Messages {
				// Finish in-flight message even if shutdown signal arrives mid-processing.
				c.processMessage(msg)
			}
		}
	}
}

func (c *Consumer) reclaimLoop(ctx context.Context, consumerName string) {
	ticker := time.NewTicker(c.opts.ClaimInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.ReclaimOnce(ctx, consumerName)
		}
	}
}

// ReclaimOnce runs XAUTOCLAIM to recover pending messages idle longer than ClaimIdle.
func (c *Consumer) ReclaimOnce(ctx context.Context, consumerName string) int {
	if ctx.Err() != nil {
		return 0
	}
	msgs, _, err := c.rdb.XAutoClaim(ctx, &redis.XAutoClaimArgs{
		Stream:   c.opts.Stream,
		Group:    c.opts.Group,
		Consumer: consumerName,
		MinIdle:  c.opts.ClaimIdle,
		Start:    "0-0",
		Count:    20,
	}).Result()
	if err != nil {
		if !errors.Is(err, redis.Nil) && ctx.Err() == nil {
			slog.Warn("xautoclaim error", "err", err)
		}
		return 0
	}
	for _, msg := range msgs {
		c.processMessage(msg)
	}
	return len(msgs)
}

func (c *Consumer) processMessage(msg redis.XMessage) {
	msgCtx, cancel := context.WithTimeout(context.Background(), c.opts.InFlightTimeout)
	defer cancel()

	evt, err := decodeEvent(msg.Values)
	if err != nil {
		slog.Error("malformed stream message; sending to dead-letter", "msg_id", msg.ID, "err", err)
		c.sendToDeadLetter(msgCtx, msg, err, 1)
		return
	}

	if err := c.handler.HandlePostCreated(msgCtx, msg.ID, evt); err != nil {
		attempts := c.recordAttempt(msgCtx, msg.ID)
		slog.Warn("stream message processing failed",
			"msg_id", msg.ID, "post_id", evt.PostID, "attempt", attempts, "max", c.opts.MaxRetries, "err", err)
		if attempts >= int64(c.opts.MaxRetries) {
			c.sendToDeadLetter(msgCtx, msg, err, attempts)
		}
		// Otherwise leave unacknowledged in pending list so XAUTOCLAIM retries it after ClaimIdle.
		return
	}

	if err := c.rdb.XAck(msgCtx, c.opts.Stream, c.opts.Group, msg.ID).Err(); err != nil {
		slog.Error("xack failed", "msg_id", msg.ID, "err", err)
		return
	}
	_ = c.rdb.Del(msgCtx, retryKey(msg.ID)).Err()
}

func (c *Consumer) recordAttempt(ctx context.Context, msgID string) int64 {
	k := retryKey(msgID)
	n, err := c.rdb.Incr(ctx, k).Result()
	if err != nil {
		return 1
	}
	_ = c.rdb.Expire(ctx, k, DefaultProcessedTTL).Err()
	return n
}

func (c *Consumer) sendToDeadLetter(ctx context.Context, msg redis.XMessage, cause error, attempts int64) {
	vals := map[string]any{
		"originalId": msg.ID,
		"error":      cause.Error(),
		"attempts":   strconv.FormatInt(attempts, 10),
	}
	for k, v := range msg.Values {
		vals[k] = v
	}
	if err := c.rdb.XAdd(ctx, &redis.XAddArgs{
		Stream: c.opts.DeadLetterStream,
		Values: vals,
	}).Err(); err != nil {
		slog.Error("failed writing to dead-letter stream", "msg_id", msg.ID, "err", err)
		return
	}
	if err := c.rdb.XAck(ctx, c.opts.Stream, c.opts.Group, msg.ID).Err(); err != nil {
		slog.Error("failed xack after dead-letter", "msg_id", msg.ID, "err", err)
	}
	_ = c.rdb.Del(ctx, retryKey(msg.ID)).Err()
}

func retryKey(msgID string) string { return "retry:" + msgID }

// ClaimProcessed atomically marks a stream message ID as processed via SETNX + TTL
// so non-idempotent side effects (such as trending hashtag increments) execute at most once.
func ClaimProcessed(ctx context.Context, rdb *redis.Client, msgID string) (bool, error) {
	return rdb.SetNX(ctx, "processed:"+msgID, "1", DefaultProcessedTTL).Result()
}

func decodeEvent(values map[string]any) (PostCreatedEvent, error) {
	postID, _ := values["postId"].(string)
	authorID, _ := values["authorId"].(string)
	if postID == "" || authorID == "" {
		return PostCreatedEvent{}, errors.New("missing postId or authorId")
	}
	msStr, _ := values["createdAtMs"].(string)
	ms, err := strconv.ParseInt(msStr, 10, 64)
	if err != nil {
		return PostCreatedEvent{}, fmt.Errorf("invalid createdAtMs %q: %w", msStr, err)
	}
	var tags []string
	if rawTags, ok := values["hashtags"].(string); ok && rawTags != "" {
		if err := json.Unmarshal([]byte(rawTags), &tags); err != nil {
			return PostCreatedEvent{}, fmt.Errorf("invalid hashtags json: %w", err)
		}
	}
	return PostCreatedEvent{
		PostID:      postID,
		AuthorID:    authorID,
		Hashtags:    tags,
		CreatedAtMs: ms,
	}, nil
}
