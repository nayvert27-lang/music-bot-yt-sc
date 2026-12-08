<a id="top"></a>

# 🎵 Music Bot (Go)

**Languages / Языки:** [🇷🇺 Русский](#russian) · [🇬🇧 English](#english)

## Содержание / Table of contents

- [🇷🇺 Русский](#russian)
  - [Архитектура](#архитектура)
  - [Поток данных](#поток-данных)
  - [Python Media Worker](#python-media-worker)
  - [Кэш file_id](#кэш-file_id)
  - [Требования и запуск](#требования-и-запуск)
  - [Деплой (Oracle Cloud Always Free)](#деплой-oracle-cloud-always-free)
  - [Graceful shutdown](#graceful-shutdown)
  - [Ограничения](#ограничения)
  - [Ключевые решения](#ключевые-решения)
- [🇬🇧 English](#english)
  - [Architecture](#architecture)
  - [Data flow](#data-flow)
  - [Python Media Worker](#python-media-worker-1)
  - [`file_id` cache](#file_id-cache)
  - [Requirements & running](#requirements--running)
  - [Deployment (Oracle Cloud Always Free)](#deployment-oracle-cloud-always-free)
  - [Graceful shutdown](#graceful-shutdown-1)
  - [Limitations](#limitations)
  - [Key design decisions](#key-design-decisions)

---

<a id="russian"></a>

# 🇷🇺 Русский

[⬆ Наверх](#top) · [🇬🇧 Switch to English](#english)

Telegram-бот для поиска и скачивания музыки из SoundCloud и YouTube.
Чистая архитектура (`handler` → `service` → `repository`), Worker Pool, graceful shutdown.
Также распознаёт песни из голосовых и кружков (Shazam) и понимает ссылки на треки Яндекс.Музыки.

## Архитектура

```text
cmd/bot/main.go           — точка входа, wiring, graceful shutdown
internal/config           — загрузка .env через caarlos0/env
internal/model            — доменные типы (Source, Track, User, AudioCache, Recognition)
internal/repository
├── postgres.go           — pgxpool: users, audio_cache
├── redis.go              — go-redis v9: временный кэш поиска (TTL)
└── fileid.go             — кэш file_id (Redis поверх PostgreSQL), хранилище распознаваний
internal/search           — умный поиск, автокоррекция запросов, нормализатор TrackKey
internal/service
├── music.go              — yt-dlp поиск, бизнес-логика
├── media.go              — HTTP-клиент Python Media Worker
└── worker.go             — WorkerPool + yt-dlp скачивание + ffmpeg
internal/handler          — telebot v3: команды, меню, callback-и
migrations                — SQL-миграции (golang-migrate)
python-worker             — FastAPI-воркер: Shazam + Яндекс.Музыка
```

## Поток данных

1. Пользователь отправляет текстовый запрос.
2. `handler` вызывает `MusicService.SearchAndStore`.
3. `YTDLP.Search` запускает `yt-dlp --dump-json --flat-playlist` с `context.WithTimeout(15s)`.
4. Результаты сохраняются в Redis по ключу `search:{uuid}` с TTL 15 минут.
5. В `callback_data` кладётся только короткий ключ (обходим лимит Telegram в 64 байта).
6. При клике сначала проверяется кэш `file_id` (Redis → PostgreSQL).
7. При промахе задача уходит в `WorkerPool` (3 горутины), каждая выполняет `yt-dlp -x --audio-format mp3 ...`.
8. `file_id` сохраняется в `audio_cache`, временный файл удаляется через `defer`.

## Python Media Worker

`python-worker/` — внутренний HTTP-сервис (FastAPI, порт 8000, наружу не публикуется).
Бот обращается к нему по `MEDIA_WORKER_URL`.

- `POST /recognize` — файл голосового/кружка → `ffmpeg` (15 с, mono wav) → `shazamio` → `{found, artist, title}`.
  Бот отвечает исполнителем и названием + кнопка «Скачать» → лучший результат из `internal/search`.
- `POST /resolve/yandex` — ссылка на трек Яндекс.Музыки → artist/title из `ld+json` / `og:title` →
  поиск в SoundCloud/YouTube.
- Если `MEDIA_WORKER_URL` пуст, обе функции отключены, остальной бот работает как раньше.

## Кэш file_id

`audio_cache` (PostgreSQL) хранит `file_id` по URL и по нормализованному ключу `track_key`
(`search.TrackKey`: без учёта регистра, скобок, feat. и порядка слов), поверх — Redis-слой (`FILE_ID_REDIS_TTL`).
Повторный запрос того же трека (в т.ч. из Shazam/Яндекса) отдаётся мгновенно без скачивания.

## Требования и запуск

- Docker + Docker Compose
- Токен от [@BotFather](https://t.me/BotFather)

```bash
cp .env.example .env
# вставь BOT_TOKEN в .env

docker compose up --build
```

Миграции применяются сервисом `migrate` автоматически до старта бота.

### Локальная разработка (без Docker)

Нужны локально: PostgreSQL, Redis, yt-dlp, ffmpeg.

```bash
go mod download
go run ./cmd/bot
```

## Деплой (Oracle Cloud Always Free)

Все образы мультиархитектурные (`amd64` / `arm64`), поэтому стек работает на инстансах Ampere A1.
У всех сервисов `restart: unless-stopped` (кроме одноразового `migrate`).
Postgres и Redis слушают только `127.0.0.1`.

```bash
docker compose up -d --build
```

## Graceful shutdown

По SIGINT / SIGTERM:

1. `bot.Stop()` — прекращает приём апдейтов.
2. `WorkerPool.Shutdown()` — закрывает канал задач и ждёт завершения активных воркеров.
3. `pool.Close()` / `rdb.Close()` — закрываются соединения (через `defer`).

## Ограничения

- Bot API: до 50 MB на файл. При 192 kbps трек до 15 минут укладывается с запасом.
- `file_id` привязан к токену бота: при смене токена `audio_cache` нужно очистить.
- yt-dlp периодически ломается при изменениях на стороне YouTube / SoundCloud —
  держите образ в актуальном состоянии (пересобирайте Dockerfile).
- Яндекс.Музыка может показывать капчу автоматическим запросам — тогда ссылку не удастся разобрать.
- Скачивание с SoundCloud / YouTube для личного использования — серая зона с точки зрения ToS.

## Ключевые решения

| Решение | Обоснование |
|---|---|
| Слои `handler` → `service` → `repository` | Зависимости направлены внутрь; `handler` не знает про SQL, `repository` не знает про Telegram |
| `context.WithTimeout` на каждый `yt-dlp` | Поиск — 15 с, скачивание — 2 мин; зависший процесс убивается автоматически |
| Worker Pool с буферизированным каналом | Ограничивает параллельные `yt-dlp`/`ffmpeg`, не даёт положить CPU и диск |
| Redis TTL 15 мин для результатов поиска | Обходит лимит `callback_data` в 64 байта; ключ — `search:{uuid}` |
| `defer os.Remove` в воркере | Гарантированное удаление временного mp3 даже при панике |
| `pgxpool` вместо `database/sql` | Нативный протокол PostgreSQL, лучший перфоманс, first-class `context` |
| `signal.NotifyContext` | Идиоматичный graceful shutdown без ручного `select` |
| Многоступенчатый Dockerfile | Финальный образ ~150 MB вместо ~1 GB с Go-тулчейном |
| Отдельный Python-воркер по внутреннему HTTP | Shazam и разбор HTML удобнее в экосистеме Python; Go-бот остаётся компактным и работает, даже если воркер недоступен |

---

<a id="english"></a>

# 🇬🇧 English

[⬆ Back to top](#top) · [🇷🇺 Перейти к русской версии](#russian)

A Telegram bot for searching and downloading music from SoundCloud and YouTube.
Clean architecture (`handler` → `service` → `repository`), a worker pool and graceful shutdown.
It also recognizes songs from voice messages and video notes (Shazam) and understands Yandex Music track links.

## Architecture

```text
cmd/bot/main.go           — entry point, wiring, graceful shutdown
internal/config           — .env loading via caarlos0/env
internal/model            — domain types (Source, Track, User, AudioCache, Recognition)
internal/repository
├── postgres.go           — pgxpool: users, audio_cache
├── redis.go              — go-redis v9: temporary search cache (TTL)
└── fileid.go             — file_id cache (Redis over PostgreSQL), recognition store
internal/search           — smart search engine, query correction, TrackKey normalizer
internal/service
├── music.go              — yt-dlp search, business logic
├── media.go              — HTTP client for the Python media worker
└── worker.go             — WorkerPool + yt-dlp download + ffmpeg
internal/handler          — telebot v3: commands, menus, callbacks
migrations                — SQL migrations (golang-migrate)
python-worker             — FastAPI media worker: Shazam + Yandex Music
```

## Data flow

1. The user sends a text query.
2. `handler` calls `MusicService.SearchAndStore`.
3. `YTDLP.Search` runs `yt-dlp --dump-json --flat-playlist` under `context.WithTimeout(15s)`.
4. Results are stored in Redis under `search:{uuid}` with a 15-minute TTL.
5. Only a short key goes into `callback_data` (Telegram limits it to 64 bytes).
6. On click, the `file_id` cache is checked first (Redis → PostgreSQL).
7. On a miss, the task goes to the `WorkerPool` (3 goroutines), each running `yt-dlp -x --audio-format mp3 ...`.
8. The `file_id` is saved to `audio_cache`; the temporary file is removed via `defer`.

## Python Media Worker

`python-worker/` is an internal HTTP service (FastAPI, port 8000, not published outside Docker).
The bot reaches it through `MEDIA_WORKER_URL`.

- `POST /recognize` — voice message / video note → `ffmpeg` (15 s, mono wav) → `shazamio` → `{found, artist, title}`.
  The bot replies with the artist and title and a **Download** button that picks the best result from `internal/search`.
- `POST /resolve/yandex` — Yandex Music track link → artist/title from `ld+json` / `og:title` →
  fed into the SoundCloud/YouTube search.
- If `MEDIA_WORKER_URL` is empty, both features are disabled and the rest of the bot works as before.

## `file_id` cache

`audio_cache` (PostgreSQL) stores the Telegram `file_id` by track URL and by a normalized `track_key`
(`search.TrackKey`: ignores case, brackets, `feat.` and word order), with a Redis layer on top (`FILE_ID_REDIS_TTL`).
A repeated request for the same track — including one coming from Shazam or Yandex — is answered instantly
without downloading anything.

## Requirements & running

- Docker + Docker Compose
- A token from [@BotFather](https://t.me/BotFather)

```bash
cp .env.example .env
# put your BOT_TOKEN into .env

docker compose up --build
```

Migrations are applied automatically by the `migrate` service before the bot starts.

### Local development (without Docker)

You need locally: PostgreSQL, Redis, yt-dlp, ffmpeg.

```bash
go mod download
go run ./cmd/bot
```

## Deployment (Oracle Cloud Always Free)

All images are multi-arch (`amd64` / `arm64`), so the stack runs on Ampere A1 instances.
Every service has `restart: unless-stopped` (except the one-shot `migrate` job).
Postgres and Redis listen on `127.0.0.1` only.

```bash
docker compose up -d --build
```

## Graceful shutdown

On SIGINT / SIGTERM:

1. `bot.Stop()` — stops accepting updates.
2. `WorkerPool.Shutdown()` — closes the task channel and waits for active workers.
3. `pool.Close()` / `rdb.Close()` — connections are closed (via `defer`).

## Limitations

- Bot API: up to 50 MB per file. At 192 kbps a track of up to 15 minutes fits comfortably.
- `file_id` is bound to the bot token: clear `audio_cache` if you change the token.
- yt-dlp breaks from time to time when YouTube / SoundCloud change — keep the image up to date (rebuild the Dockerfile).
- Yandex Music may show a captcha to automated requests; in that case the link cannot be resolved.
- Downloading from SoundCloud / YouTube for personal use is a grey area with regard to their ToS.

## Key design decisions

| Decision | Rationale |
|---|---|
| `handler` → `service` → `repository` layers | Dependencies point inward; `handler` knows nothing about SQL, `repository` knows nothing about Telegram |
| `context.WithTimeout` on every `yt-dlp` | Search — 15 s, download — 2 min; a hung process is killed automatically |
| Worker Pool with a buffered channel | Caps concurrent `yt-dlp`/`ffmpeg` runs, protecting CPU and disk |
| Redis TTL of 15 min for search results | Works around the 64-byte `callback_data` limit; key — `search:{uuid}` |
| `defer os.Remove` in the worker | The temporary mp3 is removed even on panic |
| `pgxpool` instead of `database/sql` | Native PostgreSQL protocol, better performance, first-class `context` |
| `signal.NotifyContext` | Idiomatic graceful shutdown without a manual `select` |
| Multi-stage Dockerfile | Final image ~150 MB instead of ~1 GB with the Go toolchain |
| Separate Python worker over internal HTTP | Shazam and HTML parsing live in the Python ecosystem; the Go bot stays small and degrades gracefully if the worker is down |
