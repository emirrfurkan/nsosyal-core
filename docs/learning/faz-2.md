# Faz 2 — Öğrendiklerim

1. Şifreler düz metin ya da hızlı hash (SHA-256) ile değil, yavaş ve tuzlu (salted) `bcrypt` (cost 10–12) ile saklanır; `PasswordHash` alanına `json:"-"` ve özel `slog.LogValuer` eklenerek log/yanıt sızıntısı engellenir.
2. Giriş hatasında yanlış şifre ve olmayan kullanıcı için birebir aynı 401 mesajı dönülür; ayrıca kullanıcı bulunamadığında sabit bir dummy hash ile bcrypt karşılaştırması yapılarak zamanlama (timing) üzerinden kullanıcı tespiti zorlaştırılır.
3. Access token (JWT, 15 dk) stateless doğrulama sağlar (`sub`, `role`, `jti`, `exp`); `WithValidMethods(["HS256"])` ile `alg: none` ve algoritma karıştırma saldırıları kapatılır.
4. Refresh token `crypto/rand` ile üretilen 32 byte rastgele değerdir; veritabanında yalnızca SHA-256 hash'i tutulur, böylece DB sızsa bile token doğrudan kullanılamaz.
5. Refresh rotation her yenilemede eski token'ı iptal edip yenisini tek transaction içinde yazar (`UPDATE ... WHERE revoked_at IS NULL`).
6. Reuse detection: iptal edilmiş bir refresh token tekrar gelirse çalıntı şüphesiyle o kullanıcının tüm aktif refresh token'ları iptal edilir.
7. Gin auth middleware'i `Authorization: Bearer ...` başlığını doğrulayıp kimlik bilgilerini context'e yazar; `RequireRole("admin")` ayrı bir middleware olarak yetkilendirmeyi (403) kimlik doğrulamadan (401) ayırır.
8. Sahiplik kontrolü (`actor.UserID == targetID || actor.Role == "admin"`) service katmanında uygulanarak HTTP'den bağımsız test edilebilir hale getirilir.
9. `binding` validator etiketleriyle DTO seviyesinde doğrulama yapılır, `validator.ValidationErrors` tek tip 422 hata zarfına çevrilir; SQL'de yalnızca parametreli sorgular kullanılır.
10. Saat (`now func() time.Time`) enjekte edildiğinde süresi dolmuş JWT ve refresh token testleri beklemeden (`time.Sleep` olmadan) deterministik çalışır.
