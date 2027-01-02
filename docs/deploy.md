# Üretim (VPS / Bulut) Deploy Rehberi

## 1. Sunucu Hazırlığı (Ubuntu / Oracle Cloud / Hetzner / DigitalOcean)

```bash
# Docker ve Compose v2 kurulumu
curl -fsSL https://get.docker.com | sh
sudo usermod -aG docker "$USER"
```

## 2. Repo ve Gizli Değişkenler (`.env`)

Sırlar kesinlikle repoya yazılmaz; yalnızca sunucudaki `.env` dosyasında bulunur (`chmod 600 .env`):

```bash
git clone https://github.com/emirrfurkan/nsosyal-core.git
cd nsosyal-core

cat > .env <<EOF
# Alan adınız varsa yazın (Caddy otomatik Let's Encrypt HTTPS açar); yoksa :80 bırakın
DOMAIN=:80

POSTGRES_USER=nsosyal
POSTGRES_PASSWORD=$(openssl rand -hex 24)
POSTGRES_DB=nsosyal

COUCHBASE_USERNAME=Administrator
COUCHBASE_PASSWORD=$(openssl rand -hex 24)
COUCHBASE_BUCKET=nsosyal
COUCHBASE_SCOPE=app

REDIS_PASSWORD=$(openssl rand -hex 24)
JWT_SECRET=$(openssl rand -hex 32)
EOF
chmod 600 .env
```

## 3. Ayağa Kaldırma ve Doğrulama

```bash
docker compose -f docker-compose.prod.yml up -d --build
curl http://localhost/health
curl http://localhost/ready
```

`docker-compose.prod.yml`'de PostgreSQL, Couchbase ve Redis portları internete kapalıdır; dışarıya yalnızca Caddy (`80`/`443`) açılır.

## 4. (İsteğe Bağlı) GitHub Actions ile Otomatik SSH Deploy

Repo **Settings → Secrets and variables → Actions** altından:
- **Secrets:** `DEPLOY_HOST`, `DEPLOY_USER`, `DEPLOY_SSH_KEY`, `DEPLOY_PATH`
- **Variable:** `ENABLE_AUTO_DEPLOY=true`

eklendiğinde `main` branch'ine her merge sonrası sunucu otomatik güncellenir.
