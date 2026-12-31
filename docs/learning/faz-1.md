# Faz 1 — Öğrendiklerim

1. Katmanlı mimaride handler sadece HTTP'yi bilir; iş kuralı service'te, SQL repository'de durur.
2. Interface'i kullanan tarafta tanımlamak (handler'daki `UserService`) bağımlılığı tersine çevirir ve test için sahte uygulama yazmayı kolaylaştırır.
3. `signal.NotifyContext` ile SIGINT/SIGTERM bir context iptaline dönüşür; `srv.Shutdown(ctx)` yeni bağlantı almayı keser, açık istekleri bitirmesini bekler.
4. `pgxpool` bağlantıları yeniden kullanır; açılışta `Ping` ile "bağlandım sandım ama bağlanmadım" durumunu erken yakalarım.
5. Benzersizlik kontrolünü kodda değil veritabanı kısıtında yapmak yarış koşulunu ortadan kaldırır; `23505` hata kodu ve kısıt adıyla hangi alanın çakıştığını bulurum.
6. `COALESCE($2, username)` ile nil pointer'ı NULL olarak geçip tek sorguda kısmi güncelleme yapılabilir.
7. Tek tip hata zarfı istemcinin hata işlemesini sadeleştirir; 500'de detay sadece loga yazılır, dışarı sızmaz.
8. Migration'ların hem up hem down yönü test edilmeli; CI'da up → down → up çalıştırıyorum.
9. Multi-stage Dockerfile: derleme imajı büyük, final imaj (distroless, non-root) sadece statik binary'yi içerir.
10. Compose'da `depends_on: condition: service_healthy / service_completed_successfully` ile başlatma sırası garanti edilir: Postgres hazır → migration bitti → API.
