// Seed and PostgreSQL performance benchmark tool (Faz 3).
//
// Usage:
//
//	DATABASE_URL="postgres://..." go run ./cmd/seed -users=100000 -follows=1000000 -benchmark
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	numUsers := flag.Int("users", 100_000, "number of users to seed")
	numFollows := flag.Int("follows", 1_000_000, "approximate number of follow rows to seed")
	reset := flag.Bool("reset", false, "truncate users and follows before seeding")
	runBench := flag.Bool("benchmark", false, "run EXPLAIN ANALYZE, COUNT vs counter, and N+1 vs JOIN benchmarks")
	flag.Parse()

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		fmt.Fprintln(os.Stderr, "DATABASE_URL is required")
		os.Exit(1)
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		fmt.Fprintln(os.Stderr, "connect:", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "ping:", err)
		os.Exit(1)
	}

	if *reset {
		if _, err := pool.Exec(ctx, `TRUNCATE follows, refresh_tokens, users CASCADE`); err != nil {
			fmt.Fprintln(os.Stderr, "truncate:", err)
			os.Exit(1)
		}
	}

	if *numUsers > 0 {
		if err := seedData(ctx, pool, *numUsers, *numFollows); err != nil {
			fmt.Fprintln(os.Stderr, "seed:", err)
			os.Exit(1)
		}
	}

	if *runBench {
		if err := runBenchmarks(ctx, pool); err != nil {
			fmt.Fprintln(os.Stderr, "benchmark:", err)
			os.Exit(1)
		}
	}
}

func seedData(ctx context.Context, pool *pgxpool.Pool, numUsers, numFollows int) error {
	start := time.Now()
	fmt.Printf("Seeding %d users...\n", numUsers)
	_, err := pool.Exec(ctx, `
		INSERT INTO users (username, email, password_hash, role)
		SELECT
			'seed_user_' || i,
			'seed_user_' || i || '@example.com',
			'$2a$04$seedplaceholderhash0000000000000000000000000000000000',
			'user'
		FROM generate_series(1, $1) AS i
		ON CONFLICT DO NOTHING
	`, numUsers)
	if err != nil {
		return fmt.Errorf("insert users: %w", err)
	}
	fmt.Printf("Users ready in %v\n", time.Since(start).Round(time.Millisecond))

	// Create ~numFollows deterministic follow edges: each user follows `perUser` distinct targets.
	perUser := max(numFollows/numUsers, 1)
	fStart := time.Now()
	fmt.Printf("Seeding ~%d follow edges (%d per user)...\n", numUsers*perUser, perUser)
	_, err = pool.Exec(ctx, `
		WITH numbered AS (
			SELECT id, row_number() OVER (ORDER BY id) AS rn
			FROM users
			WHERE username LIKE 'seed_user_%'
		),
		cnt AS (SELECT count(*) AS total FROM numbered)
		INSERT INTO follows (follower_id, followee_id, created_at)
		SELECT
			a.id,
			b.id,
			now() - ((a.rn + s) % 86400) * interval '1 second'
		FROM numbered a
		CROSS JOIN generate_series(1, $1) AS s
		CROSS JOIN cnt
		JOIN numbered b ON b.rn = ((a.rn + s - 1) % cnt.total) + 1
		WHERE a.id <> b.id
		ON CONFLICT DO NOTHING
	`, perUser)
	if err != nil {
		return fmt.Errorf("insert follows: %w", err)
	}

	// Give the first user 500 extra followers so N+1 vs JOIN and EXPLAIN benchmarks have a rich target.
	_, err = pool.Exec(ctx, `
		WITH target AS (SELECT id FROM users WHERE username = 'seed_user_1' LIMIT 1)
		INSERT INTO follows (follower_id, followee_id, created_at)
		SELECT u.id, target.id, now() - (row_number() OVER ()) * interval '1 second'
		FROM users u, target
		WHERE u.id <> target.id
		LIMIT 500
		ON CONFLICT DO NOTHING
	`)
	if err != nil {
		return fmt.Errorf("boost target followers: %w", err)
	}

	// Reconcile denormalized follower_count and following_count columns.
	_, err = pool.Exec(ctx, `
		UPDATE users u SET
			follower_count  = COALESCE((SELECT count(*) FROM follows f WHERE f.followee_id = u.id), 0),
			following_count = COALESCE((SELECT count(*) FROM follows f WHERE f.follower_id = u.id), 0)
	`)
	if err != nil {
		return fmt.Errorf("reconcile counters: %w", err)
	}

	if _, err := pool.Exec(ctx, `ANALYZE users; ANALYZE follows;`); err != nil {
		return fmt.Errorf("analyze: %w", err)
	}

	var uCount, fCount int64
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&uCount)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM follows`).Scan(&fCount)
	fmt.Printf("Follows + counters ready in %v (total users=%d, follows=%d)\n",
		time.Since(fStart).Round(time.Millisecond), uCount, fCount)
	return nil
}

func runBenchmarks(ctx context.Context, pool *pgxpool.Pool) error {
	var targetID string
	if err := pool.QueryRow(ctx, `SELECT id FROM users WHERE username = 'seed_user_1'`).Scan(&targetID); err != nil {
		return fmt.Errorf("find target user: %w", err)
	}

	// 1. EXPLAIN ANALYZE: with index vs without index (transactional DROP INDEX + ROLLBACK).
	const explainFollowersQuery = `
		EXPLAIN (ANALYZE, BUFFERS)
		SELECT u.id, u.username, f.created_at
		  FROM follows f
		  JOIN users u ON u.id = f.follower_id
		 WHERE f.followee_id = $1
		 ORDER BY f.created_at DESC, f.follower_id DESC
		 LIMIT 20`

	fmt.Println("\n=== EXPLAIN ANALYZE: WITH INDEX (follows_followee_created_idx) ===")
	planWith, err := explainAnalyze(ctx, pool, explainFollowersQuery, targetID)
	if err != nil {
		return err
	}
	fmt.Println(planWith)

	fmt.Println("\n=== EXPLAIN ANALYZE: WITHOUT INDEX (transactional DROP + ROLLBACK) ===")
	planWithout, err := explainWithoutIndex(ctx, pool, explainFollowersQuery, targetID)
	if err != nil {
		return err
	}
	fmt.Println(planWithout)

	// 2. COUNT(*) vs denormalized follower_count column (100 iterations).
	const iters = 100
	t0 := time.Now()
	var cnt int
	for range iters {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM follows WHERE followee_id = $1`, targetID).Scan(&cnt); err != nil {
			return err
		}
	}
	countDur := time.Since(t0)

	t1 := time.Now()
	var cachedCnt int
	for range iters {
		if err := pool.QueryRow(ctx, `SELECT follower_count FROM users WHERE id = $1`, targetID).Scan(&cachedCnt); err != nil {
			return err
		}
	}
	colDur := time.Since(t1)
	fmt.Printf("\n=== COUNT(*) vs Denormalized Column (%d runs, count=%d/%d) ===\n", iters, cnt, cachedCnt)
	fmt.Printf("COUNT(*):         total=%v  avg=%v\n", countDur.Round(time.Microsecond), (countDur / iters).Round(time.Microsecond))
	fmt.Printf("follower_count:   total=%v  avg=%v\n", colDur.Round(time.Microsecond), (colDur / iters).Round(time.Microsecond))

	// 3. N+1 vs single JOIN query for 100 followers.
	const pageSize = 100
	tN1 := time.Now()
	rows, err := pool.Query(ctx, `
		SELECT follower_id FROM follows
		 WHERE followee_id = $1
		 ORDER BY created_at DESC, follower_id DESC
		 LIMIT $2`, targetID, pageSize)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		var uname string
		if err := pool.QueryRow(ctx, `SELECT username FROM users WHERE id = $1`, id).Scan(&uname); err != nil {
			return err
		}
	}
	nPlusOneDur := time.Since(tN1)

	tJoin := time.Now()
	jRows, err := pool.Query(ctx, `
		SELECT u.id, u.username
		  FROM follows f
		  JOIN users u ON u.id = f.follower_id
		 WHERE f.followee_id = $1
		 ORDER BY f.created_at DESC, f.follower_id DESC
		 LIMIT $2`, targetID, pageSize)
	if err != nil {
		return err
	}
	joinCount := 0
	for jRows.Next() {
		var id, uname string
		if err := jRows.Scan(&id, &uname); err != nil {
			jRows.Close()
			return err
		}
		joinCount++
	}
	jRows.Close()
	joinDur := time.Since(tJoin)

	fmt.Printf("\n=== N+1 (%d+1 queries) vs Single JOIN (1 query, %d rows) ===\n", len(ids), joinCount)
	fmt.Printf("N+1:  %v\n", nPlusOneDur.Round(time.Microsecond))
	fmt.Printf("JOIN: %v\n", joinDur.Round(time.Microsecond))
	return nil
}

func explainAnalyze(ctx context.Context, pool *pgxpool.Pool, query string, arg any) (string, error) {
	rows, err := pool.Query(ctx, query, arg)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return "", err
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), rows.Err()
}

func explainWithoutIndex(ctx context.Context, pool *pgxpool.Pool, query string, arg any) (string, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `DROP INDEX IF EXISTS follows_followee_created_idx`); err != nil {
		return "", err
	}
	rows, err := tx.Query(ctx, query, arg)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return "", err
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), rows.Err()
}
