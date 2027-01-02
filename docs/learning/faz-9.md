# Faz 9 — Öğrendiklerim

1. Üretim `docker-compose.prod.yml` dosyasında gizli değişkenler için `${VAR:?required}` sözdizimi kullanmak, eksik `.env` ile zayıf varsayılan şifrelerle başlatma hatasını engeller.
2. Veritabanı portlarını (`5432`, `8091`, `6379`) üretimde host'a açmamak, tüm veri katmanını yalnızca iç Docker ağına izole ederek saldırı yüzeyini küçültür.
3. Reverse proxy olarak Caddy kullanmak, alan adı verildiğinde sıfır ek konfigürasyonla otomatik Let's Encrypt HTTPS sertifikası ve yenilemesi sağlar.
4. Güvenlik başlıkları (`X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`) ve sıkıştırma (`gzip`/`zstd`) uygulama kodu yerine reverse proxy katmanında merkezi yönetilir.
5. `ENABLE_PPROF=false` ve `GIN_MODE=release` üretim ayarlarıyla hata ayıklama uçları kapatılır.
6. Redis'in üretimde `--requirepass` ile korunması ve AOF kalıcılığının açık tutulması hem güvenlik hem yeniden başlatma dayanıklılığı sağlar.
7. Opsiyonel SSH deploy workflow'u (`deploy.yml`), gizli anahtarlar tanımlı değilken sessizce atlanarak fork veya demo ortamlarında CI'ı kırmaz.
8. Mimari kararları (`docs/decisions.md`), gerçek veritabanı ölçümlerini (`docs/performance.md`) ve gerçek `k6` yük testi sonuçlarını (`docs/loadtest.md`) README'de birleştirmek projeyi mülakatta savunulabilir hale getirir.
9. Repo topic etiketleri (`go`, `redis`, `couchbase`, `postgresql`, `docker`) ve semantik sürüm etiketleri (`v0.1.0` → `v1.0.0`) projenin keşfedilebilirliğini ve disiplinini gösterir.
10. Her fazın ayrı Issue, branch, CI kontrolü ve squash PR ile ilerlemesi temiz bir üretim git geçmişi oluşturur.
