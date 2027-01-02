# Faz 7 — Öğrendiklerim

1. Gönderi oluşturmayı `Couchbase → XADD stream:post_created → 201` akışına ayırmak API gecikmesini takipçi sayısından tamamen bağımsız kılar.
2. Redis Streams consumer group (`XGROUP CREATE ... MKSTREAM` + `XREADGROUP ... BLOCK`) birden fazla worker goroutine'inin aynı kuyruğu iş paylaşarak tüketmesini sağlar.
3. İşlenemeyen veya çöken worker'ın elinde kalan mesajlar Pending Entries List'te (PEL) durur; `XAUTOCLAIM` 60 sn boşta kalan mesajları başka bir worker'a devrederek veri kaybını önler.
4. Zehirli (poison) mesajların sonsuz döngüye girmesini engellemek için deneme sayısı izlenir ve 5 başarısız denemeden sonra mesaj `stream:dead_letter`'a yazılıp `XACK` ile ana kuyruktan düşülür.
5. At-least-once teslimatta bir mesaj birden fazla kez gelebilir: `ZADD` doğal idempotenttir; `ZINCRBY` gibi idempotent olmayan trend sayaçları ise `SETNX processed:{msgId}` + TTL ile korunur.
6. Worker graceful shutdown sırasında yeni `XREADGROUP` çağrılarını durdurur, işlemdeki mesajı tamamlayıp `XACK` gönderir ve `sync.WaitGroup` ile tüm goroutine'lerin temiz kapanmasını bekler.
7. Saatlik trend kovaları (`trending:{YYYYMMDDHH}`, 48 saat TTL) + `ZUNIONSTORE` ile kayan zaman penceresi (1h/6h/12h/24h/48h) esnek biçimde birleştirilir.
8. `GET /api/v1/trending` sonucunu 60 sn Redis'te cache'lemek her istekte `ZUNIONSTORE` çalışmasını engeller.
9. Tek multi-stage Dockerfile içinde hem `/api` hem `/worker` binary'lerini derlemek, `docker-compose.yml`'de aynı imajın farklı `entrypoint` ile iki servis olarak çalışmasını sağlar.
10. `PostPublisher` arayüzü sayesinde Faz 6'daki senkron fan-out'tan Faz 7'deki Redis Streams üreticisine geçiş `PostService` koduna dokunmadan yalnızca `main.go` wiring değişikliğiyle yapıldı.
