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


