# Faz 8 — Öğrendiklerim

1. OpenAPI 3.0 şemasını `//go:embed` ile binary'ye gömmek, distroless konteynerde dış dosya bağımlılığı olmadan `/swagger/index.html` ve Bearer `Authorize` düğmesinin çalışmasını sağlar.
2. Postman koleksiyonuna test script'i ekleyip (`pm.environment.set('token', ...)`) giriş sonrası token'ı otomatik saklamak manuel kopyala-yapıştırı ortadan kaldırır.
3. `X-Request-ID` middleware'i her isteğe benzersiz bir izleme kimliği verir; hem HTTP yanıt başlığına hem `context.Context`'e taşınarak hata loglarıyla istek logları birebir eşleştirilebilir.
4. Gin'in düz metin logger'ı yerine standart `log/slog` JSON handler kullanmak, durum koduna göre seviye (`Info`/`Warn`/`Error`) ve yapılandırılmış alanlarla (`latency_ms`, `user_id`, `request_id`) log analizini kolaylaştırır.
5. CI'da hem PostgreSQL hem Redis servislerini ayağa kaldırarak `auth → follow → post → Redis Streams → worker → feed → trending → logout` akışını `go test -race` ile uçtan uca test etmek gerçek entegrasyon hatalarını merge öncesi yakalar.
6. `.dockerignore` içinde tüm `docs` klasörünü hariç tutmak `//go:embed` kullanan `docs/swagger` paketini kırdı; `!docs/swagger` istisnası ile temiz çözüldü.
7. `k6` yük testinde `thresholds` (`p(95)<200`, `rate<0.01`) tanımlamak performans regresyonlarını otomatik başarısızlık koşuluna dönüştürür.
8. 20 VU ile 35 saniyede 42.258 istek (**1.107 req/s**, **p95 = 3,24 ms**, **%0 hata**) alarak cache açıkken `p95`'in %14,7 iyileştiğini gerçek sayılarla ölçtüm.
9. `pprof` uçlarını (`net/http/pprof`) `ENABLE_PPROF=true` bayrağı arkasına gizlemek geliştirme/yük testi sırasında profilleme imkânı verirken üretimde saldırı yüzeyini kapatır.
10. Branch korumasında `lint`, `test` (`-race` + coverage) ve `docker` build'in zorunlu olması `main` branch'inin her zaman derlenebilir ve testli kalmasını garanti eder.
