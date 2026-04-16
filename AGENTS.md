# AGENTS.md

## 1) Что это за проект

`lol-leaderboard` (публичный repo: `DilucAnton/loltracker`) — Go веб-приложение для аналитики RU ladder в League of Legends.

Ключевая идея архитектуры:
- Riot API используется как источник сырья.
- Сайт рендерит страницы из PostgreSQL (Neon), а не из тяжелых live-запросов.
- Данные дополняются фоновыми воркерами (snapshot, enrichment, match sync, season backfill).

---

## 2) Текущий стек

- Backend: Go
- DB: PostgreSQL (Neon)
- HTML templates + CSS (без SPA-фреймворка)
- Containerization: Docker
- Runtime VPS: Ubuntu + Docker Compose
- Reverse proxy + HTTPS: Caddy (как systemd сервис на хосте)
- CI/CD: GitHub Actions (build image -> push GHCR -> deploy on VPS)

---

## 3) Основные страницы и маршруты

- `/` — главная (RU Checker · Сегодня), сводка за день
- `/leaderboard` — apex ladder RU, пагинация, поиск игроков
- `/today` — кто играл сегодня, интерактивный поиск + клиентские сортировки
- `/player/{slug}` — страница игрока, top champions (30d / season_2026)
- `/admin/ops` — ops-мониторинг ingestion/backfill + runtime метрики API
- `/api/players/search?q=...` — подсказки поиска
- `/admin/sync` — ручной sync (служебный)
- `/test/account` — служебный Riot тестовый endpoint

Роутинг в: `cmd/web/main.go`.

---

## 4) Что уже работает стабильно

- Snapshot ladder в фоне:
  - обновляет `leaderboard_current`
  - пишет `leaderboard_history` не на каждый проход (реже)
- Enrichment игроков (Riot ID + иконка + уровень)
- Slug routing игрока (`/player/{slug}`) вместо PUUID URL
- Матчи и чемпион-статы:
  - `player_matches`
  - `player_champion_stats` с period (`30d`, `season_2026`)
  - page-triggered refresh профиля с TTL и in-flight lock
- Season backfill worker:
  - идет порциями по offset
  - берёт ranked solo (`queue_id=420`)
  - останавливается на матчах старше старта сезона
- RU Checker home + today analytics из БД
- Поиск игроков в leaderboard c выпадающими подсказками
- На `/today`: локальный (client-side) поиск/сортировка без перезагрузки
- Кликабельные строки таблиц (переход на профиль)

---

## 5) Важные таблицы БД

- `players`
  - identity: `puuid`, `game_name`, `tag_line`, `region`, `profile_icon_id`, `summoner_level`
  - routing: `slug`
- `leaderboard_current`
- `leaderboard_history`
- `sync_runs`
- `player_matches` (уникальность `(player_id, match_id)`)
- `player_sync_state`
  - `last_match_sync_at`, `champion_stats_updated_at`, ...
  - season backfill поля: `season_backfill_offset`, `season_backfill_matches_count`, `season_backfill_status`, `season_backfill_last_run_at`, `season_backfill_completed_at`
- `player_champion_stats`
  - критично: уникальность на `(player_id, champion_name, period_type)`

Миграции в `migrations/`, включая:
- `009_player_sync_state_season_backfill.sql`
- `010_players_summoner_level.sql`

---

## 6) Riot API: как используется

Используемые вызовы:
- `league-exp.entries` — ladder snapshot (CH/GM/Master)
- `account-v1.by-puuid` — Riot ID
- `summoner-v4.by-puuid` — profile icon + level
- `match-v5.ids-by-puuid` — список match id (с пагинацией start/count)
- `match-v5.match-by-id` — детали матча (queue/champion/win/KDA/time)

Ограничения:
- 429 встречаются регулярно, особенно на enrichment/match-v5.
- Нельзя получить “все матчи игрока” одним запросом.
- Deep history = многократные `ids-by-puuid` + `match-by-id` порциями.

---

## 7) Фоновые процессы (очень важно)

Запускаются из `cmd/web/main.go`:

1. Snapshot sync:
- тикер: ~2 минуты
- timeout: 300s

2. Enrichment:
- тикер: ~30 секунд

3. Season backfill:
- тикер: ~25 секунд
- timeout: 90s
- `seasonBackfillPlayerBatchSize = 3`

4. Player page match sync:
- триггер: открытие player page
- TTL: `15m`
- батч: `10` матчей

Флаги окружения:
- `LOL_SAFE_MODE=true` выключает все фоновые процессы
- `LOL_DISABLE_SNAPSHOT_SYNC=true`
- `LOL_DISABLE_ENRICHMENT=true`
- `LOL_DISABLE_SEASON_BACKFILL=true`
- `LOL_DISABLE_PLAYER_PAGE_MATCH_SYNC=true`

---

## 8) Текущий baseline UI/UX

- Общая шапка сайта в `templates/base.html`
- Основные страницы: home/leaderboard/today/player/admin_ops
- Тема: `static/css/styles.css`
- Лидерборд:
  - top-1/2/3 rank pill стили (gold/silver/bronze)
  - поиск с dropdown подсказками
- Today:
  - поиск внутри списка игроков дня
  - сортировки (rank/matches/wr) в 3 состояния: default/asc/desc
  - всё без reload страницы

---

## 9) Прод окружение и деплой

Домены:
- основной: `loltracker.ru`
- (при необходимости) `www.loltracker.ru`

VPS:
- `72.56.37.5`
- пользователь для деплоя: `deploy`
- app dir: `/opt/loltracker`

Reverse proxy:
- Caddy как системный сервис на VPS
- app слушает `127.0.0.1:4000` через compose

CI/CD (`.github/workflows/deploy.yml`):
- trigger: push в `main`
- build image -> GHCR
- upload `docker-compose.yml` на VPS
- remote deploy через SSH action

На сервере обязательно:
- `/opt/loltracker/.env.production` существует и заполнен

Ключевые переменные:
- `DATABASE_URL`
- `RIOT_API_KEY`
- `APP_IMAGE` (обычно автоматически через workflow env override)

---

## 10) Локальная разработка

Запуск:
- `go run ./cmd/web`

Полезно для безопасного локального запуска без фоновой нагрузки:
- `LOL_SAFE_MODE=true go run ./cmd/web`

Симптомы и частые проблемы:
- Neon TLS reset/connection reset by peer — бывает транзиентно, обычно помогает повтор.
- 401 Riot API — истёк dev key, нужно обновить `RIOT_API_KEY`.
- 429 Riot API — ожидаемо при активной загрузке, воркеры должны это учитывать.
- Ошибки slug migration на старой базе — см. `migrations/003_player_slug.sql` (там были фиксы идемпотентности/дедупа).

---

## 11) Git-процесс и договоренность с пользователем

- Договоренность: не делать `commit/push/deploy` без явной команды пользователя “выкладываем”.
- Перед выкладкой:
1. Проверить `git status`.
2. Прогнать `go test ./...`.
3. Согласовать список файлов.
4. Только потом commit -> push -> проверка GitHub Actions.

---

## 12) Как передавать проект новому агенту (очень практично)

Что нужно сделать пользователю:
1. Открыть **эту же папку** проекта: `/Users/slayyyter/Desktop/lol-leaderboard`.
2. В новый чат сразу вставить:
   - краткую цель (что делаем сейчас),
   - ссылку/текст: “читай `AGENTS.md` в корне проекта”,
   - при необходимости скриншот проблемы.
3. Уточнить режим: “локально тестим, без деплоя” или “после проверки деплоим”.

Что НЕ нужно делать:
- Не нужно копировать проект в другой каталог.
- Не нужно вручную “загружать” код, если чат открыт в той же workspace-папке.

---

## 13) Важный комментарий по `migrations/003_player_slug.sql`

- `003` уже содержит защитные правки под старые данные (идемпотентность/дедуп slug), чтобы уменьшить падения на `duplicate key` по slug.
- Это миграция “исторически сложная”: её нельзя бездумно переписывать после того, как она уже применена в части сред.
- Практика:
1. Если нужно изменить поведение slug дальше — создавать новую миграцию (`011_...sql`, `012_...sql`), а не ломать старую `003`.
2. `003` трогать только осознанно и с проверкой на существующей базе.
3. Если на локали падает именно на `003`, сначала проверить данные `players` на дубли/пустые значения slug.

---

## 14) Приоритеты на ближайшие шаги

1. Довести UX today/leaderboard:
- понятные фильтры/индикаторы
- отсутствие “прыжков” layout при оверлеях и dropdown

2. Улучшить прозрачность ingestion:
- доработки `/admin/ops`
- четкие статусы backfill и причины “почему 0/N”

3. Season backfill ускорение без убийства лимитов:
- smarter scheduling и приоритеты
- аккуратная стратегия retries после 429

4. Данные/метрики:
- расширять daily analytics на базе `player_matches`, а не live Riot-запросов

---

## 15) Что нельзя ломать

- Принцип “DB-first rendering” (не тащить тяжелые Riot вызовы в page load)
- Уникальность `player_champion_stats` с `period_type`
- Ограничение по Riot API (429-safe behavior)
- Безопасность секретов (`.env.production`, ключи, токены — не коммитить)

---

## 16) Быстрый чеклист для нового чата

1. Проверить `git status` и согласовать, что именно дорабатываем.
2. Запустить локально (`LOL_SAFE_MODE` по ситуации).
3. Если задача UI — правки в шаблонах + CSS + (при необходимости) JS в шаблонах.
4. Если задача ingestion/backfill — правки сервисов + `player_sync_state`/репо слой.
5. Прогнать `go test ./...`.
6. Показать пользователю, что изменено, как проверить локально.
7. Только по команде пользователя: commit -> push -> deploy.
