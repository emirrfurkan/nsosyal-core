# Teknik Kararlar

Her karar: bağlam → seçenekler → karar → sonuç.

## 001 — Katmanlı mimari ve elle bağımlılık enjeksiyonu (Faz 1)

**Bağlam:** Proje 10 faz boyunca büyüyecek; PostgreSQL, Couchbase ve Redis eklenecek.

**Karar:** `handler → service → repository` katmanları. Repository bir interface; service bu interface'e bağımlı. Handler, service'i yine kendi tarafında tanımlanan küçük bir interface üzerinden kullanır. Bağımlılıklar `main.go`'da constructor'larla bağlanır; DI framework'ü (wire, fx) kullanılmadı.

**Neden:** Service testleri veritabanı olmadan in-memory fake ile milisaniyeler içinde çalışır. Veritabanı değişirse sadece repository değişir. Elle DI, küçük projede okunabilirliği korur; bağımlılık grafiği tek dosyada görünür.

## 002 — Hata modeli (Faz 1)

**Karar:** Repository sürücü hatalarını domain hatalarına çevirir (`pgx.ErrNoRows → model.ErrNotFound`, `23505 unique_violation → *model.ConflictError{Field}`). Handler bunları tek bir `handleError` fonksiyonunda HTTP koduna eşler. Bilinmeyen hatalar loglanır, istemciye sadece genel mesaj döner.

**Neden:** Üst katmanlar Postgres'e özgü hata kodlarını bilmez; iç detaylar (host, SQL) dışarı sızmaz.

## 003 — Kullanıcı adı / e-posta benzersizliği veritabanında (Faz 1)

**Karar:** Çakışma kontrolü "önce SELECT, sonra INSERT" ile değil, `UNIQUE` kısıtı ve hata eşlemesiyle yapılır.

**Neden:** SELECT-then-INSERT yarış koşuluna açıktır (iki istek aynı anda "yok" görür). Kısıt atomiktir. Kısıt adları (`users_username_key`) migration'da açıkça verildi ki hangi alanın çakıştığı güvenilir şekilde bulunabilsin.

## 004 — Sayfalama: Faz 1'de offset (Faz 1)

**Karar:** `/users` listesinde `limit/offset`; `limit` varsayılan 20, en fazla 100.

**Sonuç:** Büyük offset'lerde Postgres atlanan satırları yine de tarar. Faz 3'teki takipçi listeleri ve Faz 6'daki feed için cursor pagination kullanılacak.

## 005 — JWT Access + Veritabanında Hash'li Refresh Token Rotation (Faz 2)

**Bağlam:** API'nin stateless ölçeklenebilir olması, aynı zamanda oturum iptali ve çalıntı token koruması sağlaması gerekiyor.

**Karar:** Kısa ömürlü (15 dk) HS256 JWT access token (`sub`, `role`, `jti`, `exp`) + uzun ömürlü (varsayılan 14 gün) 32-byte `crypto/rand` refresh token. Veritabanında refresh token'ın kendisi değil SHA-256 hash'i tutulur. Her `/auth/refresh` çağrısında eski token tek transaction'da iptal edilip yenisi üretilir (rotation). İptal edilmiş bir refresh token tekrar sunulursa (reuse detection), kullanıcının tüm oturumları iptal edilir.

**Neden:** Kısa ömürlü JWT her istekte DB sorgusunu engellerken, hash'li refresh token + rotation çalıntı token'ın sessizce kullanılmasını engeller. Faz 5'te `jti` kara listesi Redis'e eklendiğinde logout anlık olarak access token'ı da geçersiz kılacak.

## 006 — Takipçi/Takip Sayaçları: `COUNT(*)` Yerine Transactional Sayaç Kolonu (Faz 3)

**Bağlam:** Her profil yanıtında `follower_count` ve `following_count` alanlarının dönmesi gerekiyor.

**Seçenekler:**
1. Her profil isteğinde `SELECT COUNT(*) FROM follows WHERE ...` çalıştırmak.
2. `users` tablosunda denormalize `follower_count` ve `following_count` kolonları tutup `follows` ekleme/silme ile **aynı transaction** içinde güncellemek.

**Karar:** Seçenek 2 (transactional sayaç kolonları).

**Neden:** Profil okuma yazmadan çok daha sıktır; sayaç kolonları profil sorgusuyla ekstra gidiş-dönüş olmadan $O(1)$ maliyetle döner (`docs/performance.md` ölçümleri). `INSERT INTO follows` ve iki `users` satırının güncellenmesi tek transaction içindedir; iki kullanıcının aynı anda birbirini takip etmesi durumunda deadlock oluşmaması için kullanıcı satırları `SELECT id FROM users WHERE id IN ($1, $2) ORDER BY id FOR UPDATE` ile deterministik sırada kilitlenir.

## 007 — Gönderi ve Yorumlar Neden Couchbase'te, Kullanıcı/Takip Neden PostgreSQL'de? (Faz 4)

**Bağlam:** Sistem hem katı ilişkisel bütünlük gerektiren kullanıcı/auth/takip verilerini hem de yüksek hacimli, şeması zamanla genişleyecek gönderi/yorum dokümanlarını barındırıyor.

**Karar:** Kullanıcılar, refresh token'lar ve takip ilişkileri **PostgreSQL**'de; gönderiler (`post::<uuid>`) ve yorumlar (`comment::<uuid>`) **Couchbase**'te tutulur.

**Neden (mülakat özeti):** Kullanıcı kayıtları, benzersiz `username`/`email` kısıtları, refresh token rotation ve takip+sayaç güncellemeleri çok-satırlı ACID transaction ve yabancı anahtar bütünlüğü ister; PostgreSQL burada en güçlü ve güvenli seçimdir. Buna karşılık gönderiler ve yorumlar çoğunlukla kendi kimliğiyle (`post::<uuid>`) tekil veya toplu (feed multi-get) okunan, içine `hashtags[]` veya ileride medya/eklenti alanları şema migration'ı olmadan eklenebilen bağımsız JSON dokümanlarıdır. Couchbase, bellek-öncelikli KV motoruyla tekil/toplu `Get` işlemlerini milisaniye altında sunarken, aynı veri üzerinde ikincil indeks + SQL++ ile yazarın gönderilerini veya gönderinin yorumlarını cursor ile sorgulamaya izin verir. Ayrıca gönderi hacmi büyüdüğünde Couchbase'i düğüm ekleyerek yatayda (sharding/vBucket) ölçeklemek ilişkisel bir tabloyu parçalamaktan çok daha kolaydır. Böylece her veritabanı kendi en güçlü olduğu iş yükünü (polyglot persistence) üstlenir.

## 008 — Redis Cache Stratejisi, Sliding Window Rate Limit ve JWT Kara Listesi (Faz 5)

**Bağlam:** Profil (`GET /users/{id}`) ve gönderi (`GET /posts/{id}`) okumaları sistemin en sıcak yollarıdır; beğeniler yoğun eşzamanlı yazma alır; logout sonrası access token'ın 15 dk daha geçerli kalması güvenlik açığı yaratabilir.

**Karar:**
- **Cache-aside + Jitter + Negatif Cache + Singleflight:** `user:{id}` ve `post:{id}` 5 dk + rastgele 0–30 sn jitter ile saklanır; güncelleme/silme/takip işlemlerinde anında silinir (invalidation). Olmayan kayıtlar 30 sn `"__NOT_FOUND__"` olarak önbelleklenir (penetration koruması); `singleflight` eşzamanlı miss'leri tek DB sorgusuna indirir (stampede koruması).
- **Beğeni:** `post:{id}:likes` Redis `SET` (`SADD`/`SREM`/`SCARD`/`SISMEMBER`) ile doğal idempotency ve pipelined toplu okuma sağlanır.
- **Rate Limit:** Sabit pencere sınır patlamalarını (boundary burst) önlemek için atomik Lua script'li ZSET sliding window (`rl:{userId|IP}:{rota}`) kullanılır; login rotasına daha sıkı limit uygulanır.
- **Logout Kara Listesi:** Çıkışta access token'ın `jti`'si kalan ömrü kadar TTL ile `bl:{jti}` olarak Redis'e yazılır ve auth middleware her istekte kontrol eder.

## 009 — Feed Mimarisi: Fan-out on Write vs Fan-out on Read ve Hibrit Çözüm (Faz 6)

**Bağlam:** Sosyal medyada ana akış (`GET /api/v1/feed`) okuma/yazma oranı ~100:1 olan en yoğun endpoint'tir; gecikmenin milisaniyeler içinde kalması gerekir.

**Seçenekler:**
1. **Fan-out on read (pull):** Kullanıcı feed'i her açtığında takip ettiği tüm hesapların gönderileri birleştirilip sıralanır. Yazma ucuzdur ama okuma takip edilen sayısıyla ($O(k \log n)$) büyür ve pahalıdır.
2. **Fan-out on write (push):** Gönderi atıldığında takipçilerin Redis ZSET (`feed:{userId}`, en fazla 800 öğe) kutusuna `postId` + zaman damgası (ms) yazılır; okuma yalnızca bir `ZREVRANGEBYSCORE` + Couchbase toplu `GetByIDs` olur ($O(1)$ okuma).
3. **Hibrit (celebrity eşiği):** Normal kullanıcılar (<10k takipçi) fan-out on write ile dağıtılır; çok takipçili (celebrity) hesapların gönderileri milyonlarca ZSET'e yazılmaz, okuma anında (pull) kullanıcının ZSET akışıyla birleştirilir.

**Karar:** Bu projede **fan-out on write** + boş/kayıp feed için **pull geri dönüşü** (fallback) uygulandı. Çok takipçili hesaplarda senkron fan-out'un API yanıt süresini uzatma sorunu Faz 7'de Redis Streams + asenkron worker ile çözülecek; milyonlarca takipçili gerçek üretim ölçeğinde ise yukarıdaki hibrit eşik yaklaşımına geçilebilir.

## 010 — Asenkron Kuyruk Seçimi: Redis Streams vs Kafka / RabbitMQ (Faz 7)

**Bağlam:** `POST /api/v1/posts` isteği içinde binlerce takipçinin feed'ini güncellemek API yanıt süresini uzatır; fan-out ve trend hashtag hesaplaması asenkron bir worker'a ayrılmalıdır.

**Seçenekler:**
1. **Apache Kafka:** Yüksek throughput, uzun saklama ve replay için endüstri standardı ancak ek ZooKeeper/KRaft + broker kurulum ve RAM maliyeti yüksek.
2. **RabbitMQ:** Esnek routing ama ayrı bir servis ve bellek yükü ekler.
3. **Redis Streams (`XADD` / `XREADGROUP` / `XAUTOCLAIM`):** Hâlihazırda yığında bulunan Redis üzerinde kalıcı (AOF) mesaj akışı, consumer group, pending list (PEL), retry ve dead-letter desteği sunar.

**Karar:** Redis Streams (`stream:post_created`, `feed-workers` consumer group, 5 deneme sonrası `stream:dead_letter`).

**Neden:** Yeni bir altyapı bileşeni eklemeden API yazma süresini milisaniyelere indirir, `XAUTOCLAIM` ile çöken worker'ın yarıda bıraktığı mesajları geri alır ve `SETNX processed:{msgId}` ile at-least-once teslimatta bile trend sayaçlarının çift sayılmasını engeller. Trafik tek Redis düğümünü aşarsa `PostPublisher` arayüzü sayesinde Kafka'ya geçiş yalnızca yeni bir adapter yazmakla sınırlıdır.






