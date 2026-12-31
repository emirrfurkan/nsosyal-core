# NSosyal-Core

[![CI](https://github.com/emirrfurkan/nsosyal-core/actions/workflows/ci.yml/badge.svg)](https://github.com/emirrfurkan/nsosyal-core/actions/workflows/ci.yml)

Go ile yazılmış, ölçeklenebilir bir sosyal medya backend'i. Kullanıcılar ve takip ilişkileri **PostgreSQL**'de, gönderiler **Couchbase**'te, cache / feed / kuyruk **Redis**'te tutulur.

> Durum: **Faz 1 — İskelet ve ilk API** tamamlandı. Yol haritası için [issue'lara](https://github.com/emirrfurkan/nsosyal-core/issues) bakın.

## Hızlı başlangıç

Gereksinim: Docker (Compose v2).

```bash
git clone https://github.com/emirrfurkan/nsosyal-core.git && cd nsosyal-core
docker compose up -d --build
curl http://localhost:8080/health
```

`docker compose up` sırasıyla Postgres'i (healthcheck'li) başlatır, migration'ları çalıştırır ve API'yi ayağa kaldırır.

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
    C[İstemci] -->|HTTP/JSON| H[handler<br/>Gin]
    H --> S[service<br/>iş kuralları]
    S --> R[repository<br/>interface]
    R --> PG[(PostgreSQL)]
```

- **handler**: HTTP'yi çözer, hataları tek tip formata çevirir. Veritabanına dokunmaz.
- **service**: doğrulama, normalizasyon, sayfalama sınırları.
- **repository**: `UserRepository` interface'i + pgx uygulaması. Testlerde in-memory fake kullanılır.
- Bağımlılıklar `cmd/api/main.go` içinde constructor'larla elle enjekte edilir.
- `SIGINT`/`SIGTERM` gelince sunucu yeni bağlantı almayı bırakır, açık istekleri bitirir (graceful shutdown).

## API

| Metot | Yol | Açıklama | Başarılı | Hatalar |
|---|---|---|---|---|
| GET | `/health` | Liveness | 200 | — |
| GET | `/ready` | Veritabanı erişilebilir mi | 200 | 503 |
| POST | `/api/v1/users` | Kullanıcı oluştur | 201 | 400, 409, 422 |
| GET | `/api/v1/users?limit=&offset=` | Listele (varsayılan 20, en fazla 100) | 200 | 400 |
| GET | `/api/v1/users/{id}` | Getir | 200 | 404 |
| PATCH | `/api/v1/users/{id}` | Kısmi güncelle | 200 | 400, 404, 409, 422 |
| DELETE | `/api/v1/users/{id}` | Sil | 204 | 404 |

Örnek:

```bash
curl -i -X POST localhost:8080/api/v1/users \
  -H 'Content-Type: application/json' \
  -d '{"username":"emir","email":"emir@example.com"}'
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
| `validation_error` | 422 | İş kuralı ihlali (ör. kullanıcı adı formatı) |
| `not_found` | 404 | Kaynak ya da rota yok |
| `conflict` | 409 | Kullanıcı adı / e-posta alınmış |
| `internal_error` | 500 | Beklenmeyen hata (detay sadece loglanır) |

## Proje yapısı

```
cmd/api/              giriş noktası, DI, graceful shutdown
internal/config/      ortam değişkenleri
internal/handler/     HTTP katmanı (Gin)
internal/service/     iş kuralları
internal/repository/  PostgreSQL + in-memory uygulamalar
internal/model/       varlıklar ve domain hataları
migrations/           golang-migrate SQL dosyaları (up/down)
docs/                 kararlar, öğrenme notları
```

## Test ve CI

- Service ve handler için table-driven unit testler (in-memory fake repository).
- Repository için gerçek Postgres'e karşı integration test (`TEST_DATABASE_URL` varsa çalışır).
- GitHub Actions: `go vet`, `golangci-lint`, migration up → down → up, `go test -race` + coverage, Docker build.

## Lisans

MIT
