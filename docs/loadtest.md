# Yük Testi Raporu (`k6`)

Senaryo dosyası: [`loadtest/k6_scenario.js`](../loadtest/k6_scenario.js)

## Test Kurulumu

- **Ortam:** 5 konteynerlik tam Docker Compose yığını (`postgres:17-alpine`, `couchbase:community`, `redis:7-alpine`, `nsosyal-core /api`, `nsosyal-core /worker`)
- **Profil:** 35 saniye ramping VU (`5 → 20 → 20 → 0` VU), her iterasyonda:
  1. `GET /api/v1/feed?limit=20` (Redis ZSET + Couchbase toplu KV `GetByIDs`)
  2. `GET /api/v1/users/{id}` (Redis cache-aside + PostgreSQL)
  3. `GET /api/v1/posts/{id}` (Redis cache-aside + Couchbase KV + Redis like stats)
  4. `GET /api/v1/trending?window=24h` (60 sn cached `ZUNIONSTORE`)
  5. Her 5 iterasyonda bir `POST /api/v1/posts` (Couchbase KV `Insert` + Redis Streams `XADD` → asenkron worker)
- **Eşikler:** `p(95) < 200 ms`, `http_req_failed < %1`

Tekrar üretmek için:

```bash
docker run --rm --network nsosyal_default -e BASE_URL=http://api:8080 \
  -v "$(pwd)/loadtest:/scripts:ro" grafana/k6:latest run /scripts/k6_scenario.js
```

## Sonuç Tablosu (Cache Açık vs Cache Kapalı)

| Mod | Toplam İstek | Throughput (`req/s`) | Ortalama (`avg`) | `p(90)` | `p(95)` | Hata Oranı | Eşik Durumu |
|---|---:|---:|---:|---:|---:|---:|---|
| **Cache Açık (`CACHE_ENABLED=true`)** | 42.258 | **1.107,2 req/s** | 1,53 ms | 2,56 ms | **3,24 ms** | **%0,00** (0/42.258) | ✅ Geçti |
| **Cache Kapalı (`CACHE_ENABLED=false`)** | 42.099 | **1.103,8 req/s** | 1,57 ms | 2,86 ms | **3,80 ms** | **%0,00** (0/42.099) | ✅ Geçti |

## Bulgular ve Darboğaz Analizi (`pprof`)

1. **Eşiklerin çok altında gecikme:** 20 eşzamanlı VU altında **1.107 req/s** yükte `p(95) = 3,24 ms` (200 ms hedefinin ~61× altında) ve **%0 hata** elde edildi.
2. **Cache etkisi:** `CACHE_ENABLED=true` ile `p(95)` **3,80 ms → 3,24 ms** (%14,7 iyileşme) düştü; aynı zamanda sıcak `/users/{id}` ve `/posts/{id}` okumalarının neredeyse tamamı PostgreSQL/Couchbase yerine Redis'ten karşılandı.
3. **Asenkron fan-out etkisi:** `POST /api/v1/posts` isteği fan-out'u Redis Streams + `cmd/worker`'a devrettiği için yazma istekleri de düşük milisaniye aralığında kaldı.
4. **Profilleme (`pprof`):** `ENABLE_PPROF=true` ile `/debug/pprof/profile` ve `/debug/pprof/heap` uçları açılabilir (üretimde varsayılan olarak kapalıdır). Yük altında en yüksek CPU payı `bcrypt` (yalnızca setup login sırasında, cost=12) ve JSON serileştirmeye gider; sıcak okuma yolunda `singleflight` ve `pgxpool` (MaxConns=20) darboğaz oluşmasını engeller.
