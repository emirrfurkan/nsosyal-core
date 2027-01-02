# Performans Ölçümleri

Tüm ölçümler gerçek ortamda (PostgreSQL 17, Docker, `cmd/seed`) üretilen **100.000 kullanıcı** ve **1.000.500 takip kaydı** üzerinde yapılmıştır.

Tekrar üretmek için:

```bash
DATABASE_URL="postgres://nsosyal:nsosyal@localhost:5432/nsosyal?sslmode=disable" \
  go run ./cmd/seed -reset -users=100000 -follows=1000000 -benchmark
```

---

## Faz 3 — PostgreSQL İndeks, Sayaç ve N+1 Ölçümleri

### 1. Takipçi listesi: İndeksiz (Seq Scan) vs İndeksli (Index Only Scan)

Sorgu (`GET /api/v1/users/{id}/followers?limit=20`):

```sql
SELECT u.id, u.username, f.created_at
  FROM follows f
  JOIN users u ON u.id = f.follower_id
 WHERE f.followee_id = $1
 ORDER BY f.created_at DESC, f.follower_id DESC
 LIMIT 20;
```

İndeks: `follows_followee_created_idx ON follows (followee_id, created_at DESC, follower_id DESC)`

| Durum | Plan | Shared Buffers | Execution Time | Kazanç |
|---|---|---:|---:|---:|
| **Önce (indeksiz)** | `Parallel Seq Scan` + `Sort` + `Gather Merge` | 8.547 | **24.343 ms** | — |
| **Sonra (indeksli)** | `Index Only Scan using follows_followee_created_idx` | 123 | **0.161 ms** | **~151× daha hızlı**, ~69× daha az buffer |

<details>
<summary>Ham EXPLAIN (ANALYZE, BUFFERS) çıktıları</summary>

**İndeksiz (`DROP INDEX` rollback transaction içinde):**

```text
Limit  (cost=14560.66..14702.18 rows=20 width=55) (actual time=19.220..24.278 rows=20 loops=1)
  Buffers: shared hit=8546 read=1
  ->  Nested Loop  (cost=14560.66..19280.08 rows=667 width=55) (actual time=19.218..24.275 rows=20 loops=1)
        ->  Gather Merge  (cost=14560.25..14637.93 rows=667 width=24) (actual time=19.188..24.192 rows=20 loops=1)
              Workers Planned: 2 / Workers Launched: 2
              ->  Sort  (Sort Key: f.created_at DESC, f.follower_id DESC)
                    ->  Parallel Seq Scan on follows f
                          Filter: (followee_id = 'd8865945-4997-4e67-9f6f-7c7377f59203'::uuid)
                          Rows Removed by Filter: 333330
                          Buffers: shared hit=8338
        ->  Index Scan using users_pkey on users u
Planning Time: 0.286 ms
Execution Time: 24.343 ms
```

**İndeksli (`follows_followee_created_idx`):**

```text
Limit  (cost=0.84..217.71 rows=20 width=55) (actual time=0.050..0.133 rows=20 loops=1)
  Buffers: shared hit=122 read=1
  ->  Nested Loop  (cost=0.84..7233.29 rows=667 width=55) (actual time=0.049..0.130 rows=20 loops=1)
        ->  Index Only Scan using follows_followee_created_idx on follows f
              Index Cond: (followee_id = 'd8865945-4997-4e67-9f6f-7c7377f59203'::uuid)
              Heap Fetches: 20
              Buffers: shared hit=3 read=1
        ->  Index Scan using users_pkey on users u
Planning Time: 0.506 ms
Execution Time: 0.161 ms
```

</details>

---

### 2. Profil sayaçları: Her istekte `COUNT(*)` vs `users.follower_count` kolonu

510 takipçili kullanıcı üzerinde 100 ardışık çalıştırma ortalaması:

| Yöntem | 100 çalıştırma toplamı | Ortalama | Karmaşıklık |
|---|---:|---:|---|
| `SELECT count(*) FROM follows WHERE followee_id = $1` | 15.946 ms | **159 µs** | $O(\text{takipçi sayısı})$ |
| `SELECT follower_count FROM users WHERE id = $1` | 10.126 ms | **101 µs** | $O(1)$ + profil sorgusuyla bedava gelir |

Çok takipçili hesaplarda (ör. 100k+ takipçi) `COUNT(*)` farkı katlanarak büyürken denormalize kolon sabit $O(1)$ kalır ve ekstra sorgu gerektirmez.

---

### 3. N+1 problemi vs Tek `JOIN` sorgusu (100 takipçi)

| Yaklaşım | Sorgu sayısı | Süre | Kazanç |
|---|---:|---:|---:|
| **N+1** (önce 100 `follower_id`, sonra her biri için ayrı `SELECT`) | 101 | **9.873 ms** | — |
| **Tek JOIN** (`follows JOIN users`) | 1 | **1.069 ms** | **~9.2× daha hızlı** |

Gerçek ağ gecikmesinin bulunduğu üretim ortamında (uygulama ↔ DB arası 0.5–1 ms RTT) 101 gidiş-dönüş 50–100 ms+ ek yük yaratırken tek `JOIN` hâlâ ~2 ms civarında kalır.

---

## Faz 4 — Couchbase İkincil İndeks Ölçümü (`SQL++`)

Tekrar üretmek için:

```bash
COUCHBASE_CONN_STR="couchbase://127.0.0.1" go run ./cmd/cbbench -posts=1500
```

Sorgu (`GET /api/v1/users/{id}/posts?limit=20`, named parameters):

```sql
SELECT p.id, p.authorId, p.text, p.hashtags, p.createdAt
  FROM posts p
 WHERE p.authorId = $authorId
 ORDER BY p.createdAt DESC, p.id DESC
 LIMIT $limit;
```

İndeks: `CREATE INDEX idx_posts_author_created ON nsosyal.app.posts(authorId, createdAt DESC, id DESC)`

1.500 doküman üzerinde 20 ardışık çalıştırma ortalaması (`QueryScanConsistencyRequestPlus`):

| Durum | Tarama Yöntemi | Ortalama Süre | Kazanç |
|---|---|---:|---:|
| **Önce (ikincil indeks yok)** | Primary Scan | **20.448 ms** | — |
| **Sonra (`idx_posts_author_created`)** | Secondary Index Scan | **3.481 ms** | **~5.9× daha hızlı** |

Koleksiyon büyüdükçe Primary Scan süresi doküman sayısıyla doğrusal artarken ikincil indeks yalnızca ilgili yazarın girdilerini tarayarak sabit/düşük gecikmede kalır.

---

## Faz 5 — Redis Cache-Aside, Singleflight ve Rate Limit Ölçümleri

### 1. Cache Açık vs Kapalı Okuma Süresi (Tek İstemci, 100 Ardışık İstek Ortalaması)

Docker Compose ortamında (PostgreSQL + Couchbase + Redis + API) `CACHE_ENABLED=true` vs `CACHE_ENABLED=false`:

| Endpoint | Cache Açık (`CACHE_ENABLED=true`) | Cache Kapalı (`CACHE_ENABLED=false`) | Not |
|---|---:|---:|---|
| `GET /api/v1/users/{id}` | **1.330 ms** | **1.235 ms** | Tek istemcide sıcak Postgres PK (`shared buffers`) zaten ~0.2 ms |
| `GET /api/v1/posts/{id}` | **1.583 ms** | **1.219 ms** | Couchbase bellek-içi KV tekil okumada benzer gecikmede |

**Mühendislik gözlemi:** Tekil/ardışık yerel istekte sıcak DB buffer'ı ile Redis gecikmesi birbirine çok yakındır (hatta JSON marshal + ekstra Redis ağı ~0.1–0.3 ms ekler). Redis cache-aside'ın asıl kazancı **yüksek eşzamanlılıkta** PostgreSQL bağlantı havuzunu (`MaxConns=20`) koruyarak DB yükünü sıfıra yaklaştırması, negatif cache ile olmayan ID taramalarını (penetration) DB'ye iletmemesi ve `singleflight` ile aynı anahtara gelen eşzamanlı miss dalgasını (stampede) tek DB sorgusuna indirmesidir. Yüksek eşzamanlılıktaki `req/s` ve `p95` farkı Faz 8 `k6` yük testinde (`docs/loadtest.md`) ölçülecektir.

### 2. Doğrulanan Redis Davranışları

- **Singleflight stampede koruması:** 25 eşzamanlı cache miss → yalnızca **1** DB okuması (`internal/repository/redisstore/redisstore_test.go`).
- **Sliding-window rate limit:** Login rotasında sınır aşımında `429 Too Many Requests`, `Retry-After` ve `X-RateLimit-Remaining: 0` döndü.
- **Logout JWT kara listesi:** `POST /api/v1/auth/logout` sonrası aynı access token ile `GET /api/v1/auth/me` anında `401 token_revoked` döndü.


