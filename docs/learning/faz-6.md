# Faz 6 — Öğrendiklerim

1. Sosyal medyada okuma/yazma oranı çok yüksek olduğu için feed'i okuma anında birleştirmek (fan-out on read) yerine yazma anında takipçilerin Redis ZSET'ine (`feed:{userId}`) dağıtmak (fan-out on write) okumayı milisaniye seviyesine indirir.
2. Her kullanıcının feed ZSET'i `ZREMRANGEBYRANK key 0 -801` ile en fazla 800 öğede sınırlandırılarak Redis bellek tüketimi kontrol altında tutulur.
3. Yazarın takipçilerini tek seferde belleğe almak yerine PostgreSQL'den sayfalayarak (`ListFollowerIDs`) çekip Redis `Pipeline` ile 500'lük gruplar halinde `ZADD` yapmak hem belleği hem ağ gidiş-dönüşünü korur.
4. Sadece zaman damgasıyla (`score`) cursor yapmak aynı milisaniyede atılan gönderilerde tekrar veya atlamaya yol açar; `base64(scoreMs:postId)` cursor'ı ile eşit score'lar `postId < cursor.PostID` koşuluyla kesin ayrıştırılır.
5. Sayfalama sırasında yeni gönderi eklense bile cursor `(scoreMs, postId)` sabit bir noktayı gösterdiği için `OFFSET`'teki gibi kayıt kayması veya tekrar oluşmaz.
6. Redis'ten dönen `postId` listesi Couchbase'ten tek tek değil KV `BulkOp` (`GetByIDs`) ile toplu çekilir (N+1 önlenir); beğeni istatistikleri de Redis pipeline (`StatsMany`) ile tek seferde eklenir.
7. Gönderi silindiğinde milyonlarca takipçinin feed'inden anında silmek pahalıdır; okuma sırasında Couchbase'te bulunmayan ID'ler elenir ve `ZREM` ile tembel (lazy) temizlenir.
8. Yeni kullanıcı veya Redis veri kaybı durumunda (`ZCARD == 0`) takip edilenlerin son gönderilerinden feed'i yeniden oluşturan pull fallback ile sistem boş ekran göstermez.
9. `PostPublisher` arayüzü sayesinde Faz 6'da senkron fan-out yapan `PostService`, Faz 7'de tek satırla asenkron Redis Streams üreticisine dönüştürülebilecek şekilde soyutlandı.
10. Çok takipçili (celebrity) hesaplarda milyonlarca ZSET'e yazmak darboğaz yaratır; üretimde bu hesaplar için fan-out on read ile birleştirilen hibrit model tercih edilir.
