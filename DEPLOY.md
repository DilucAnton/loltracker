# LOL Tracker Deploy (VPS + Docker + GitHub Actions)

## 1) Что уже сделано

- VPS подготовлен: Docker + Docker Compose установлены.
- Firewall включен: открыты только `22`, `80`, `443`.
- Создан пользователь `deploy`.
- Рабочая папка на сервере: `/opt/ruchecker`.

## 2) Локально в проекте

Скопируй пример env и заполни значения:

```bash
cp .env.production.example .env.production
```

Обязательно заполни:

- `RIOT_API_KEY`
- `DATABASE_URL`
- `ADMIN_BASIC_AUTH` (bcrypt для Caddy)
- `APP_IMAGE` (будет `ghcr.io/<github_owner>/<image_name>:latest`)

Хэш для `ADMIN_BASIC_AUTH`:

```bash
docker run --rm caddy:2 caddy hash-password --plaintext "YOUR_PASSWORD"
```

Формат:

```text
ADMIN_BASIC_AUTH=admin <bcrypt_hash>
```

## 3) GitHub репозиторий

Инициализация:

```bash
git init
git checkout -b main
git add .
git commit -m "Initial production setup"
```

Создай пустой репозиторий на GitHub (без README), затем:

```bash
git remote add origin git@github.com:<owner>/<repo>.git
git push -u origin main
```

## 4) DNS для домена `loltracker.ru`

В панели домена добавь:

- `A` запись: `@` -> `72.56.37.5`
- `A` запись: `www` -> `72.56.37.5`

TTL можно оставить по умолчанию.

## 5) Секреты GitHub Actions

В `Settings -> Secrets and variables -> Actions`:

- `VPS_HOST` = `72.56.37.5`
- `VPS_PORT` = `22`
- `VPS_USER` = `deploy`
- `VPS_SSH_KEY` = приватный SSH-ключ для подключения к VPS
- `GHCR_USERNAME` = GitHub username (например `DilucAnton`)
- `GHCR_TOKEN` = GitHub Personal Access Token с правами на packages

## 6) Файл `.env.production` на сервере

Загрузи вручную на VPS в `/opt/ruchecker/.env.production`.

## 7) Первый запуск

После первого пуша в `main` workflow:

1. собирает docker image;
2. пушит в GHCR;
3. деплоит на VPS.

Проверка:

```bash
ssh deploy@72.56.37.5
cd /opt/ruchecker
docker compose --env-file .env.production ps
docker compose --env-file .env.production logs -f
```

## 8) Rollback

На сервере:

```bash
cd /opt/ruchecker
APP_IMAGE=ghcr.io/<owner>/<image>:<old_sha_tag> docker compose --env-file .env.production up -d app caddy
```

`<old_sha_tag>` берется из списка image tags в GHCR.
