# NSosyal-Core

[![CI](https://github.com/emirrfurkan/nsosyal-core/actions/workflows/ci.yml/badge.svg)](https://github.com/emirrfurkan/nsosyal-core/actions/workflows/ci.yml)

Go ile yazılmış, ölçeklenebilir bir sosyal medya backend'i. Kullanıcılar ve takip ilişkileri **PostgreSQL**'de, gönderiler **Couchbase**'te, cache / feed / kuyruk **Redis**'te tutulur.

> Durum: **Faz 0–9 (v1.0.0)** — Çekirdek mimari, auth, takip, Couchbase, Redis, feed, Streams worker, Swagger/Postman, CI/CD, `k6` yük testi ve üretim deploy paketi tamamlandı. Yol haritası için [issue'lara](https://github.com/emirrfurkan/nsosyal-core/issues) bakın.

## Hızlı başlangıç

Gereksinim: Docker (Compose v2).

```bash
git clone https://github.com/emirrfurkan/nsosyal-core.git && cd nsosyal-core
docker compose up -d --build
curl http://localhost:8080/health
```

`docker compose up` sırasıyla Postgres'i (healthcheck'li), migration'ları, Couchbase + init script'ini, Redis'i, API'yi (`:8080`) ve asenkron `worker` servisini ayağa kaldırır.

- **Swagger UI:** `http://localhost:8080/swagger/index.html` (`Authorize` düğmesiyle Bearer JWT destekli)
- **Postman Koleksiyonu:** [`docs/postman/nsosyal-core.postman_collection.json`](docs/postman/nsosyal-core.postman_collection.json) + [`local.postman_environment.json`](docs/postman/local.postman_environment.json) (login isteği token'ı otomatik kaydeder)

### Yerel geliştirme

```bash
cp .env.example .env
docker compose up -d postgres migrate
make run        # go run ./cmd/api
make test       # unit testler
make lint       # go vet + golangci-lint
```

## Mimari

```mermaid
flowchart LR
    C[İstemci] -->|HTTP/JSON| MW[middleware<br/>JWT Auth + Kara Liste + Rate Limit]
    MW --> H[handler<br/>Gin]
    H --> S[service<br/>cache-aside + singleflight]
    S --> RD[(Redis<br/>cache, likes, feed, streams, trending)]
    S --> R[repository<br/>interface]
    R --> PG[(PostgreSQL<br/>users, auth, follows)]
    R --> CB[(Couchbase<br/>posts, comments)]
    RD -->|XREADGROUP / XAUTOCLAIM| W[cmd/worker<br/>N goroutine fan-out & trending]
    W --> PG
    W --> RD
```

**Neden Polyglot Persistence (PostgreSQL + Couchbase)?** Kullanıcılar, refresh token'lar ve takip+sayaç güncellemeleri ACID transaction ve benzersizlik kısıtları gerektirdiği için PostgreSQL'de; yüksek hacimli, şeması esnek gönderi ve yorum dokümanları ise KV erişimi (`post::<uuid>`) ve yatay ölçeklenebilirlik avantajıyla Couchbase'te tutulur (ayrıntı: [docs/decisions.md](docs/decisions.md)).

- **middleware**: `Authorization: Bearer <jwt>` doğrular (`Authenticate`), rol kontrolü yapar (`RequireRole`).
- **handler**: HTTP'yi çözer, `validator` etiketleriyle giriş doğrulaması yapar, hataları tek tip formata çevirir. Veritabanına dokunmaz.
- **service**: iş kuralları, bcrypt parola hash'leme, refresh token rotation + reuse detection, sahiplik kontrolü.
- **repository**: `UserRepository` ve `RefreshTokenRepository` interface'leri + pgx uygulamaları. Testlerde in-memory fake'ler kullanılır.
- Bağımlılıklar `cmd/api/main.go` içinde constructor'larla elle enjekte edilir.
- `SIGINT`/`SIGTERM` gelince sunucu yeni bağlantı almayı bırakır, açık istekleri bitirir (graceful shutdown).

## Kimlik Doğrulama Akışı (Auth)

```mermaid
sequenceDiagram
    participant C as İstemci
    participant API as NSosyal API
    participant PG as PostgreSQL

    C->>API: POST /api/v1/auth/register (username, email, password)
    API->>PG: users INSERT (bcrypt hash, role=user)
    API-->>C: 201 User (şifre dönmez)

    C->>API: POST /api/v1/auth/login (email/username, password)
    API->>PG: bcrypt verify + refresh_tokens INSERT (SHA-256 hash)
    API-->>C: 200 {access_token (15dk), refresh_token (14gün)}

    C->>API: GET /api/v1/auth/me (Authorization: Bearer <access_token>)
    API-->>C: 200 User

    C->>API: POST /api/v1/auth/refresh ({refresh_token})
    API->>PG: TX: eski token revoked_at=now + yeni token INSERT
    Note over API,PG: İptal edilmiş token tekrar gelirse kullanıcının TÜM token'ları iptal edilir
    API-->>C: 200 {yeni access_token, yeni refresh_token}

    C->>API: POST /api/v1/auth/logout ({refresh_token})
    API->>PG: refresh_tokens UPDATE revoked_at=now
    API-->>C: 204 No Content
```

## API

### Genel & Auth Endpoint'leri

| Metot | Yol | Yetki | Açıklama | Başarılı | Hatalar |
|---|---|---|---|---|---|
| GET | `/health` | Açık | Liveness | 200 | — |
| GET | `/ready` | Açık | Veritabanı erişilebilir mi | 200 | 503 |
| POST | `/api/v1/auth/register` | Açık | Kayıt ol (şifre ≥ 8 karakter, bcrypt) | 201 | 400, 409, 422 |
| POST | `/api/v1/auth/login` | Açık | Giriş (access + refresh token) | 200 | 400, 401, 422 |
| POST | `/api/v1/auth/refresh` | Açık | Refresh token rotation (reuse tespitli) | 200 | 400, 401, 422 |
| POST | `/api/v1/auth/logout` | Açık | Refresh token'ı iptal et | 204 | 400, 422 |
| GET | `/api/v1/auth/me` | Bearer | Giriş yapan kullanıcının profili | 200 | 401 |

### Kullanıcı Endpoint'leri

| Metot | Yol | Yetki | Açıklama | Başarılı | Hatalar |
|---|---|---|---|---|---|
| POST | `/api/v1/users` | Admin | Kullanıcı oluştur | 201 | 400, 401, 403, 409, 422 |
| GET | `/api/v1/users?limit=&offset=` | Bearer | Listele (varsayılan 20, en fazla 100) | 200 | 400, 401 |
| GET | `/api/v1/users/{id}` | Bearer | Profil getir | 200 | 401, 404 |
| PATCH | `/api/v1/users/{id}` | Sahibi / Admin | Kısmi güncelle | 200 | 400, 401, 403, 404, 409, 422 |
| DELETE | `/api/v1/users/{id}` | Sahibi / Admin | Hesabı sil | 204 | 401, 403, 404 |

### Takip Endpoint'leri (Faz 3)

| Metot | Yol | Yetki | Açıklama | Başarılı | Hatalar |
|---|---|---|---|---|---|
| POST | `/api/v1/users/{id}/follow` | Bearer | Kullanıcıyı takip et (transactional sayaç) | 201 | 400 (kendini takip), 401, 404, 409 |
| DELETE | `/api/v1/users/{id}/follow` | Bearer | Takipten çık | 204 | 400, 401, 404 |
| GET | `/api/v1/users/{id}/followers?limit=&cursor=` | Bearer | Takipçiler (cursor pagination, tek JOIN) | 200 | 400, 401, 404 |
| GET | `/api/v1/users/{id}/following?limit=&cursor=` | Bearer | Takip edilenler (cursor pagination, tek JOIN) | 200 | 400, 401, 404 |

Performans ölçümleri (100k kullanıcı / 1M takip, `EXPLAIN ANALYZE`, `COUNT(*)` vs sayaç kolonu, N+1 vs `JOIN`) [docs/performance.md](docs/performance.md) dosyasında.

### Gönderi ve Yorum Endpoint'leri (Faz 4 — Couchbase)

| Metot | Yol | Yetki | Açıklama | Başarılı | Hatalar |
|---|---|---|---|---|---|
| POST | `/api/v1/posts` | Bearer | Gönderi oluştur (≤280 karakter, otomatik `#hashtag` çıkarma, KV `Insert`) | 201 | 400, 401, 422 |
| GET | `/api/v1/posts/{id}` | Bearer | Gönderi getir (KV `Get`) | 200 | 401, 404 |
| DELETE | `/api/v1/posts/{id}` | Sahibi / Admin | Gönderi sil (KV `Remove` + cache/like temizliği) | 204 | 401, 403, 404 |
| POST | `/api/v1/posts/{id}/like` | Bearer | Beğen (idempotent `SADD post:{id}:likes`) | 200 | 401, 404 |
| DELETE | `/api/v1/posts/{id}/like` | Bearer | Beğeniyi kaldır (`SREM`) | 204 | 401, 404 |
| GET | `/api/v1/users/{id}/posts?limit=&cursor=` | Bearer | Kullanıcının gönderileri (SQL++ named params + ikincil indeks) | 200 | 400, 401, 404 |
| POST | `/api/v1/posts/{id}/comments` | Bearer | Yorum / yanıt (`parentId`) ekle (KV `Insert`) | 201 | 400, 401, 404, 422 |
| GET | `/api/v1/posts/{id}/comments?limit=&cursor=` | Bearer | Gönderinin yorumları (SQL++ named params + cursor) | 200 | 400, 401, 404 |

### Feed ve Trend Endpoint'leri (Faz 6–7 — Fan-out Worker + Trending)

| Metot | Yol | Yetki | Açıklama | Başarılı | Hatalar |
|---|---|---|---|---|---|
| GET | `/api/v1/feed?limit=20&cursor=...` | Bearer | Kişisel akış (Redis ZSET `feed:{userId}`, max 800, `score:postId` cursor, Couchbase toplu KV okuma, boş feed'de pull fallback) | 200 | 400, 401 |
| GET | `/api/v1/trending?window=24h` | Bearer | En popüler 10 hashtag (`1h`/`6h`/`12h`/`24h`/`48h`, saatlik ZSET `ZUNIONSTORE`, 60 sn cache) | 200 | 400, 401 |

### Örnek Akış

```bash
# 1. Kayıt
curl -s -X POST localhost:8080/api/v1/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"username":"emir","email":"emir@example.com","password":"password123"}'

# 2. Giriş
TOKENS=$(curl -s -X POST localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"emir@example.com","password":"password123"}')
ACCESS=$(echo "$TOKENS" | jq -r .access_token)
REFRESH=$(echo "$TOKENS" | jq -r .refresh_token)

# 3. Korumalı endpoint
curl -s localhost:8080/api/v1/auth/me -H "Authorization: Bearer $ACCESS"

# 4. Token yenileme (rotation)
curl -s -X POST localhost:8080/api/v1/auth/refresh \
  -H 'Content-Type: application/json' \
  -d "{\"refresh_token\":\"$REFRESH\"}"

# 5. Çıkış
curl -i -X POST localhost:8080/api/v1/auth/logout \
  -H 'Content-Type: application/json' \
  -d "{\"refresh_token\":\"$REFRESH\"}"
```

### Hata formatı

Tüm hatalar aynı zarfı kullanır:

```json
{"error": {"code": "conflict", "message": "username is already taken"}}
```

| Kod | HTTP | Ne zaman |
|---|---|---|
| `invalid_json` | 400 | Gövde JSON değil |
| `invalid_query` | 400 | `limit`/`offset` geçersiz |
| `invalid_credentials` | 401 | Yanlış kullanıcı veya şifre (tek tip mesaj) |
| `unauthorized` | 401 | Token eksik, bozuk veya süresi dolmuş |
| `token_revoked` | 401 | İptal edilmiş refresh token tekrar kullanıldı |
| `forbidden` | 403 | Yetersiz rol veya başkasının profiline erişim |
| `validation_error` | 422 | İş kuralı / validator ihlali |
| `not_found` | 404 | Kaynak ya da rota yok |
| `conflict` | 409 | Kullanıcı adı / e-posta alınmış |
| `internal_error` | 500 | Beklenmeyen hata (detay sadece loglanır) |

## Proje yapısı

```
cmd/api/              giriş noktası, DI, graceful shutdown
internal/auth/        JWT TokenManager, bcrypt parola, refresh token yardımcıları
internal/config/      ortam değişkenleri (JWT_SECRET, TTL, bcrypt cost)
internal/middleware/  Bearer JWT doğrulama ve RequireRole RBAC
internal/handler/     HTTP katmanı (Gin + validator)
internal/service/     iş kuralları (UserService, AuthService)
internal/repository/  PostgreSQL + in-memory uygulamalar
internal/model/       varlıklar ve domain hataları
migrations/           golang-migrate SQL dosyaları (up/down)
docs/                 kararlar, öğrenme notları
```

## Test ve CI

- Auth, middleware (`X-Request-ID`, `slog`, JWT kara liste, sliding-window rate limit), service, queue ve handler için table-driven unit testler (`miniredis` ve in-memory fake'lerle).
- Gerçek PostgreSQL + Redis üzerinde uçtan uca entegrasyon testi (`auth → follow → post → Redis Streams → worker → feed → trending → logout`) ve gerçek Couchbase integration testi.
- GitHub Actions CI (`main` için zorunlu): `go vet`, `golangci-lint`, migration `up → down → up`, Postgres + Redis servisleriyle `go test -race -coverprofile=coverage.out ./...` ve Docker build (`/api` + `/worker`).

## Yük Testi (`k6`) ve Performans Özeti

Gerçek 5 konteynerlik yığın üzerinde `k6` (20 VU, 35 sn — ayrıntı: [`docs/loadtest.md`](docs/loadtest.md)):

| Mod | Toplam İstek | Throughput | `avg` | `p(95)` | Hata Oranı |
|---|---:|---:|---:|---:|---:|
| **Cache Açık (`CACHE_ENABLED=true`)** | 42.258 | **1.107,2 req/s** | 1,53 ms | **3,24 ms** | **%0,00** |
| **Cache Kapalı (`CACHE_ENABLED=false`)** | 42.099 | **1.103,8 req/s** | 1,57 ms | **3,80 ms** | **%0,00** |

Veritabanı & indeks ölçümleri ([`docs/performance.md`](docs/performance.md)):
- **PostgreSQL 1M takip:** `Parallel Seq Scan` (24,34 ms) → `Index Only Scan` (0,16 ms) — **~151× hızlanma**
- **PostgreSQL N+1 → JOIN (100 takipçi):** 9,87 ms → 1,07 ms — **~9,2× hızlanma**
- **Couchbase SQL++ ikincil indeks:** Primary Scan (20,45 ms) → `idx_posts_author_created` (3,48 ms) — **~5,9× hızlanma**

## Üretim Deploy (`docker-compose.prod.yml` + Caddy HTTPS)

Sunucuda `.env` dosyası oluşturup tek komutla Caddy reverse proxy + otomatik HTTPS ile yayına alınır (ayrıntılı rehber: [`docs/deploy.md`](docs/deploy.md)):

```bash
docker compose -f docker-compose.prod.yml up -d --build
```

## Lisans

MIT
