# Faz 5 — Öğrendiklerim

1. Cache-aside deseninde okuma önce Redis'e bakar, miss olursa DB'den okuyup `TTL + rastgele jitter` ile yazar; yazma/silme işlemlerinde anahtar silinerek (invalidation) bayat veri engellenir.
2. Rastgele TTL jitter (ör. 5 dk + 0–30 sn) aynı anda dolan anahtarların veritabanına dalga halinde yüklenmesini (thundering herd) kırar.
3. Cache penetration (var olmayan ID saldırıları) için `ErrNotFound` kısa süreli (30 sn) `"__NOT_FOUND__"` sentinel değeriyle negatif cache'lenir.
4. Cache stampede için `golang.org/x/sync/singleflight` aynı anahtara eşzamanlı gelen onlarca isteği tek DB sorgusunda birleştirir.
5. Beğenileri Redis `SET` (`post:{id}:likes`) içinde tutmak `SADD`/`SREM` ile doğal idempotency, `Pipeline(SCARD, SISMEMBER)` ile tek ağ gidiş-dönüşünde beğeni sayısı ve "ben beğendim mi" bilgisi verir.
6. Sabit pencere rate limit (`INCR + EXPIRE`) pencere sınırında 2× patlamaya izin verir; ZSET tabanlı sliding window (`ZREMRANGEBYSCORE` + `ZCARD` + `ZADD`) atomik Lua script ile kayan pencerede kesin sınır uygular.
7. Rate limit aşıldığında `429 Too Many Requests` ile `Retry-After` ve `X-RateLimit-Remaining` header'ları dönülür; login rotasına brute-force'a karşı daha sıkı limit konur.
8. Stateless JWT'nin en büyük eksiği olan "logout sonrası kalan ömür" sorunu, çıkışta `bl:{jti}` anahtarını yalnızca kalan TTL kadar Redis'e yazarak düşük bellek maliyetiyle çözülür.
9. `miniredis` gerçek Redis protokolünü ve Lua script'lerini bellek içinde çalıştırdığı için Docker gerektirmeden hızlı, deterministik unit testler yazılabilir (`FastForward` ile TTL testi dahil).
10. Redis'e geçici erişilemediğinde cache ve rate limit fail-open çalışarak uygulamanın ayakta kalmasını sağlar; güvenlik kritik kara liste kontrolü ise fail-closed davranır.
