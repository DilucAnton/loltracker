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
- `/leaderboard` — RU Solo Queue ladder, пагинация, поиск игроков
- `/today` — кто играл сегодня, интерактивный поиск + клиентские сортировки
- `/live-games` — live-матчи (сейчас в демо-режиме UI, см. раздел 8)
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
- `/live-games`: рабочий демо-макет страницы (без live Spectator в прод-логике при недоступном ключе)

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
- `011_players_summoner_id.sql`
- `012_players_enrichment_quarantine.sql`

---

## 6) Riot API: как используется

Используемые вызовы:
- `league-exp.entries` — ladder snapshot (CH/GM/Master)
- `account-v1.by-puuid` — Riot ID
- `summoner-v4.by-puuid` — profile icon + level
- `match-v5.ids-by-puuid` — список match id (с пагинацией start/count)
- `match-v5.match-by-id` — детали матча (queue/champion/win/KDA/time)
- `spectator/v5` и `spectator/v4` — live-проверки матчей (для `/live-games`)

Ограничения:
- 429 встречаются регулярно, особенно на enrichment/match-v5.
- Для Spectator возможны 403 даже на валидном ключе: это обычно отсутствие прав на endpoint, а не баг кода.
- Нельзя получить “все матчи игрока” одним запросом.
- Deep history = многократные `ids-by-puuid` + `match-by-id` порциями.

### 6.1) Фактическое поведение Riot API (критично, проверено в апреле 2026)

1. `league-exp`/`league-v4` по RU ладдеру сейчас отдают в основном `puuid`; `summonerId` может отсутствовать для всей выборки.
   - Следствие: нельзя строить обязательную логику на `summoner_id`.
   - В проекте `summoner_id` используется как best-effort поле, но не как hard requirement.

2. Не все `puuid` из ладдерного потока стабильно валидны для всех endpoint.
   - Реально встречается `400 Bad Request - Exception decrypting ...` на:
     - `account-v1.by-puuid`
     - `summoner-v4.by-puuid`
     - `match-v5.ids-by-puuid`
   - Это не 429/5xx и не “общий падеж API”; это невалидный/недекодируемый идентификатор для конкретного вызова.

3. `summoner-v4.by-puuid` может вернуть payload без поля `id`.
   - Поле `id` (encrypted summoner id) нельзя считать обязательным сигналом “enrichment completed”.
   - Надёжные признаки enrichment: корректные `game_name#tag_line` и `summoner_level/profile_icon`.

4. Рабочий путь восстановления идентификатора:
   - Если есть валидный `game_name#tag_line`, делаем `account-v1.by-riot-id` и получаем каноничный `puuid`.
   - После этого делаем repair записи игрока в БД и продолжаем enrichment/backfill.

### 6.2) Что означает `400` и как правильно реагировать

- `400` здесь = ошибка входных данных (идентификатор невалиден для endpoint), а не сетевой сбой.
- Правильная реакция:
  1. попробовать recovery (через `by-riot-id`, если есть name/tag),
  2. если recovery невозможен/неуспешен — не спамить ретраями в каждом цикле,
  3. пометить запись на cooldown/quarantine и перейти к следующему игроку.

### 6.3) Что уже реализовано в коде против Riot-аномалий

- Enrichment берёт кандидатов только из `leaderboard_current` (текущий RU apex), не из всей исторической `players`.
- Для устойчивых `400` в enrichment есть DB-quarantine:
  - `players.enrichment_disabled_until`
  - `players.enrichment_last_error`
  - миграция: `012_players_enrichment_quarantine.sql`
- Enrichment умеет repair `puuid` через `account-v1.by-riot-id`.
- Player page sync и season backfill также умеют recovery идентификатора перед матч-синком.
- Batch enrichment снижен до `8` на цикл для более стабильного прохождения лимитов.
- Snapshot использует `summonerName` из ladder payload как fallback имени, чтобы не показывать массовый `Unknown`.

### 6.4) Важная операционная памятка по “Unknown” на лидерборде

- Массовый `Unknown` чаще всего означает, что enrichment не успел пройти (или застрял на ошибках), а не то, что snapshot “мертв”.
- После fixes из 6.3 неизвестных имён должно становиться меньше по мере фоновых циклов.
- Для локали возможно временное ухудшение из-за транзиентных сетевых reset к Neon/Riot; обычно лечится повтором запуска.

---

## 7) Фоновые процессы (очень важно)

Запускаются из `cmd/web/main.go`:

1. Snapshot sync:
- тикер: ~2 минуты
- timeout: 300s

2. Enrichment:
- тикер: ~30 секунд
- batch: `8` игроков за цикл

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
- Основные страницы: home/leaderboard/today/live_games/player/admin_ops
- Тема: `static/css/styles.css`
- Лидерборд:
  - top-1/2/3 rank pill стили (gold/silver/bronze)
  - поиск с dropdown подсказками
- Today:
  - поиск внутри списка игроков дня
  - сортировки (rank/matches/wr) в 3 состояния: default/asc/desc
  - всё без reload страницы
- Live Games (`/live-games`, текущий демо-режим):
  - две карточки матчей 5x5 с муляжными champion icons (визуально как будущий live)
  - в карточках: переход на профиль доступен по клику на игрока
  - внизу таблица игроков: есть столбец `Чемпион`, строки с profile icon
  - клик по строке таблицы: скролл к нужной карточке + краткая подсветка карточки
  - клик по самой карточке матча ничего не делает (по договоренности)
  - блок “кто выбран” и псевдо-вкладки “Карточки/Список” удалены
  - стили/тексты приведены к LoL-терминам (без Apex-нейминга в пользовательском UI)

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
- 400 Riot API (`Exception decrypting ...`) — невалидный/недекодируемый идентификатор, нужен recovery/quarantine, а не бесконечные ретраи.
- 403 на `spectator/v5/featured-games` — у ключа нет доступа к Spectator API; live-страница может работать только в демо-режиме.
- Ошибки slug migration на старой базе — см. `migrations/003_player_slug.sql` (там были фиксы идемпотентности/дедупа).
- `duplicate key` по `idx_players_slug_unique` в enrichment:
  - причина: коллизия slug между разными игроками при upsert;
  - текущее поведение в коде: slug обновляется только если он свободен, иначе запись не падает.
- `duplicate key` по `idx_player_champion_stats_unique` в season backfill:
  - причина: конкурентные пересборки stats;
  - текущее поведение в коде: `ON CONFLICT ... DO UPDATE` в репозитории stats.

Быстрые проверки Riot endpoint (для диагностики конкретного игрока):
```bash
# 1) by-riot-id (если известен ник/тег)
curl -i -H "X-Riot-Token: $RIOT_API_KEY" \
"https://europe.api.riotgames.com/riot/account/v1/accounts/by-riot-id/<gameName>/<tagLine>"

# 2) by-puuid -> account
curl -i -H "X-Riot-Token: $RIOT_API_KEY" \
"https://europe.api.riotgames.com/riot/account/v1/accounts/by-puuid/<puuid>"

# 3) by-puuid -> summoner
curl -i -H "X-Riot-Token: $RIOT_API_KEY" \
"https://ru.api.riotgames.com/lol/summoner/v4/summoners/by-puuid/<puuid>"

# 4) match ids by puuid
curl -i -H "X-Riot-Token: $RIOT_API_KEY" \
"https://europe.api.riotgames.com/lol/match/v5/matches/by-puuid/<puuid>/ids?start=0&count=5"
```

Быстрая проверка Spectator-доступа ключа:
```bash
curl -i -H "X-Riot-Token: $RIOT_API_KEY" \
"https://ru.api.riotgames.com/lol/spectator/v5/featured-games"
```
- `200` -> Spectator доступ есть
- `403` -> нет доступа к Spectator endpoint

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

4. Live Games после получения Spectator-доступа:
- переключить `/live-games` с демо на реальные данные сервиса
- сохранить текущий UX (подсветка матча из таблицы, переходы по игрокам)

5. Данные/метрики:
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
