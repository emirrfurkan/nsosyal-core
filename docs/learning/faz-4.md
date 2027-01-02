# Faz 4 — Öğrendiklerim

1. Polyglot persistence: ACID transaction + benzersizlik kısıtı isteyen kullanıcı/auth/takip verisi PostgreSQL'de; yüksek hacimli, esnek JSON dokümanları (gönderi/yorum) Couchbase'te tutulur.
2. Couchbase hiyerarşisi `Bucket (nsosyal) → Scope (app) → Collection (posts, comments)` şeklindedir; anahtar tasarımında `post::<uuid>` ve `comment::<uuid>` öneki okunabilirlik ve KV erişimi sağlar.
3. Tek doküman işlemlerinde (`Create`, `Get`, `Delete`) SQL++ yerine doğrudan KV (`Insert`/`Get`/`Remove`) kullanmak Query katmanını atlayıp alt-milisaniye gecikme verir.
4. Çoklu doküman okumada (`GetByIDs`) KV `BulkOp` kullanarak tek tek `Get` (N+1) yerine paralel toplu okuma yapılır; silinmiş dokümanlar (`ErrDocumentNotFound`) sessizce elenir.
5. Liste sorgularında SQL++ kullanılır ve her zaman `NamedParameters` (`$authorId`, `$limit`) verilerek SQL++ injection önlenir; yazma sonrası anlık tutarlılık için `QueryScanConsistencyRequestPlus` tercih edilir.
6. JSON tarih alanlarını sabit genişlikli UTC (`2006-01-02T15:04:05.000000Z`) saklamak, SQL++ string karşılaştırmasının ve B-tree indeks sıralamasının gerçek kronolojik sırayla birebir örtüşmesini sağlar.
7. İkincil indeks `CREATE INDEX idx_posts_author_created ON posts(authorId, createdAt DESC, id DESC)` olmadan Couchbase birincil indeks taraması (Primary Scan) yapmak zorunda kalır; indeksle gecikme ciddi biçimde düşer.
8. Gönderi metni uzunluğu byte değil Unicode karakter (`utf8.RuneCountInString`) bazında 280 ile sınırlandırılmalıdır; Türkçe karakterler UTF-8'de 2 byte tutar.
9. Hashtag çıkarıcı regex (`(?:^|[\s...])#([\p{L}\p{N}_]{1,50})`) URL fragmanlarını (`example.com#sec`) ayıklar, küçük harfe çevirir ve tekrarları sıra koruyarak atar.
10. Gönderi silmede sahiplik kontrolü (`actor.UserID == post.AuthorID || actor.Role == "admin"`) service katmanında yapıldığı için Couchbase olmadan da deterministik olarak test edilebilir.
