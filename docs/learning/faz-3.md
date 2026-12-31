# Faz 3 — Öğrendiklerim

1. `PRIMARY KEY (follower_id, followee_id)` yalnızca `(follower_id)` başlangıçlı sorguları hızlandırır; `followee_id` filtresi için bileşik `(followee_id, created_at DESC, follower_id DESC)` indeksi şarttır.
2. `EXPLAIN (ANALYZE, BUFFERS)` ile 1 milyon satırda `Parallel Seq Scan + Sort` (24.34 ms, 8547 buffer) yerine `Index Only Scan` (0.16 ms, 123 buffer) elde ederek ~151× hızlanma ölçtüm.
3. Kendini takip etmeyi hem uygulama katmanında hem DB `CHECK (follower_id <> followee_id)` kısıtıyla güvenceye almak savunmada derinlik sağlar.
4. `INSERT INTO follows` ile `follower_count`/`following_count` güncellemelerini tek transaction'da yapmak sayaç sapmasını önler.
5. A→B ve B→A eşzamanlı takiplerinde deadlock riskini ortadan kaldırmak için iki `users` satırı her zaman `ORDER BY id FOR UPDATE` ile deterministik sırada kilitlenir.
6. 50 goroutine aynı takibi eşzamanlı attığında Postgres benzersiz indeks kilidi yalnızca 1 işleme izin verir (201), diğer 49'u `23505` alır (409); 500 veya çift sayaç oluşmaz.
7. Cursor (keyset) pagination `(created_at, user_id) < ($2, $3)` + `LIMIT N+1` ile `OFFSET`'in atladığı satırları tarama maliyetinden ve yeni kayıt eklendiğinde kayma/tekrar sorunundan kurtulur.
8. N+1 sorgusu 100 takipçide 101 gidiş-dönüş (9.87 ms) yaparken tek `JOIN` (1.07 ms) ~9.2× daha hızlıdır.
9. PostgreSQL'de DDL transactional olduğu için `BEGIN; DROP INDEX ...; EXPLAIN ANALYZE ...; ROLLBACK;` ile şemayı bozmadan indeksli/indeksiz karşılaştırma yapılabilir.
10. Profil okuması yazmadan çok sık olduğu için `COUNT(*)` yerine denormalize sayaç kolonu okumayı $O(1)$'e indirir.
