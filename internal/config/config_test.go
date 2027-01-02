package config

import (
	"testing"
	"time"
)

const testJWTSecret = "0123456789abcdef0123456789abcdef"

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantErr bool
		want    Config
	}{
		{
			name:    "missing DATABASE_URL",
			env:     map[string]string{"DATABASE_URL": "", "JWT_SECRET": testJWTSecret},
			wantErr: true,
		},
		{
			name:    "missing JWT_SECRET",
			env:     map[string]string{"DATABASE_URL": "postgres://x", "JWT_SECRET": ""},
			wantErr: true,
		},
		{
			name:    "short JWT_SECRET",
			env:     map[string]string{"DATABASE_URL": "postgres://x", "JWT_SECRET": "too-short"},
			wantErr: true,
		},
		{
			name: "defaults",
			env:  map[string]string{"DATABASE_URL": "postgres://x", "JWT_SECRET": testJWTSecret, "PORT": ""},
			want: Config{
				Port:              "8080",
				DatabaseURL:       "postgres://x",
				ShutdownTimeout:   10 * time.Second,
				JWTSecret:         testJWTSecret,
				AccessTokenTTL:    15 * time.Minute,
				RefreshTokenTTL:   14 * 24 * time.Hour,
				BcryptCost:        12,
				CouchbaseConnStr:  "couchbase://localhost",
				CouchbaseUsername: "Administrator",
				CouchbasePassword: "password",
				CouchbaseBucket:   "nsosyal",
				CouchbaseScope:    "app",
				RedisAddr:         "localhost:6379",
				CacheEnabled:      true,
				RateLimitGeneral:  120,
				RateLimitLogin:    10,
				RateLimitWindow:   time.Minute,
			},
		},
		{
			name: "overrides",
			env: map[string]string{
				"DATABASE_URL":      "postgres://x",
				"JWT_SECRET":        testJWTSecret,
				"PORT":              "9000",
				"SHUTDOWN_TIMEOUT":  "3s",
				"ACCESS_TOKEN_TTL":  "5m",
				"REFRESH_TOKEN_TTL": "168h",
				"BCRYPT_COST":       "10",
			},
			want: Config{
				Port:              "9000",
				DatabaseURL:       "postgres://x",
				ShutdownTimeout:   3 * time.Second,
				JWTSecret:         testJWTSecret,
				AccessTokenTTL:    5 * time.Minute,
				RefreshTokenTTL:   168 * time.Hour,
				BcryptCost:        10,
				CouchbaseConnStr:  "couchbase://localhost",
				CouchbaseUsername: "Administrator",
				CouchbasePassword: "password",
				CouchbaseBucket:   "nsosyal",
				CouchbaseScope:    "app",
				RedisAddr:         "localhost:6379",
				CacheEnabled:      true,
				RateLimitGeneral:  120,
				RateLimitLogin:    10,
				RateLimitWindow:   time.Minute,
			},
		},
		{
			name:    "bad timeout",
			env:     map[string]string{"DATABASE_URL": "postgres://x", "JWT_SECRET": testJWTSecret, "SHUTDOWN_TIMEOUT": "soon"},
			wantErr: true,
		},
		{
			name:    "bad bcrypt cost",
			env:     map[string]string{"DATABASE_URL": "postgres://x", "JWT_SECRET": testJWTSecret, "BCRYPT_COST": "8"},
			wantErr: true,
		},
		{
			name:    "bad refresh ttl",
			env:     map[string]string{"DATABASE_URL": "postgres://x", "JWT_SECRET": testJWTSecret, "REFRESH_TOKEN_TTL": "1h"},
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range []string{"PORT", "DATABASE_URL", "SHUTDOWN_TIMEOUT", "JWT_SECRET", "ACCESS_TOKEN_TTL", "REFRESH_TOKEN_TTL", "BCRYPT_COST"} {
				t.Setenv(k, "")
			}
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			got, err := Load()
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if *got != tc.want {
				t.Fatalf("got %+v, want %+v", *got, tc.want)
			}
		})
	}
}
