package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/couchbase/gocb/v2"
)

// CouchbaseConfig holds connection parameters for the Couchbase cluster.
type CouchbaseConfig struct {
	ConnStr  string
	Username string
	Password string
	Bucket   string
	Scope    string
}

// CouchbaseStore wraps a connected Couchbase cluster and application scope.
type CouchbaseStore struct {
	cluster *gocb.Cluster
	bucket  *gocb.Bucket
	scope   *gocb.Scope
}

// NewCouchbaseStore connects to Couchbase and waits until the target bucket is ready.
func NewCouchbaseStore(ctx context.Context, cfg CouchbaseConfig) (*CouchbaseStore, error) {
	cluster, err := gocb.Connect(cfg.ConnStr, gocb.ClusterOptions{
		Authenticator: gocb.PasswordAuthenticator{
			Username: cfg.Username,
			Password: cfg.Password,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("connect couchbase: %w", err)
	}

	bucket := cluster.Bucket(cfg.Bucket)
	waitTimeout := 15 * time.Second
	if dl, ok := ctx.Deadline(); ok {
		if rem := time.Until(dl); rem > 0 && rem < waitTimeout {
			waitTimeout = rem
		}
	}
	if err := bucket.WaitUntilReady(waitTimeout, nil); err != nil {
		_ = cluster.Close(nil)
		return nil, fmt.Errorf("couchbase bucket %q not ready: %w", cfg.Bucket, err)
	}

	return &CouchbaseStore{
		cluster: cluster,
		bucket:  bucket,
		scope:   bucket.Scope(cfg.Scope),
	}, nil
}

// Scope returns the configured Couchbase scope (`app`).
func (s *CouchbaseStore) Scope() *gocb.Scope { return s.scope }

// Cluster returns the underlying gocb.Cluster.
func (s *CouchbaseStore) Cluster() *gocb.Cluster { return s.cluster }

// Ping verifies KV connectivity to the Couchbase bucket.
func (s *CouchbaseStore) Ping(ctx context.Context) error {
	_, err := s.bucket.Ping(&gocb.PingOptions{
		ServiceTypes: []gocb.ServiceType{gocb.ServiceTypeKeyValue},
		Context:      ctx,
	})
	return err
}

// Close closes the Couchbase cluster connection cleanly.
func (s *CouchbaseStore) Close() error {
	return s.cluster.Close(nil)
}
