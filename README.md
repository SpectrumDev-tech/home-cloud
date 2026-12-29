# Home Cloud

Личное облачное хранилище (backend API) на Go, PostgreSQL и chi. Проект задуман как замена облачным дискам для домашнего сервера: сначала на ноутбуке с Ubuntu, затем на отдельном устройстве с доступом 24/7.

## Возможности

- **Авторизация и доверенные устройства:** регистрация, вход с привязкой к конкретному устройству, пара JWT access-токен (15 мин) + refresh-токен (30 дней, хранится в БД в виде SHA-256 хеша) с ротацией. Список активных устройств и отзыв доступа у любого из них.
- **Виртуальная файловая система:** создание, просмотр, перемещение и удаление папок любой вложенности. Файлы лежат на диске под UUID-именами, а структура папок и настоящие имена хранятся в PostgreSQL.
- **Синхронизация диска и БД:** при удалении папки рекурсивным SQL-запросом (`WITH RECURSIVE`) собираются и удаляются все вложенные файлы и их превью на диске.
- **Потоковая загрузка и стриминг видео:** загрузка через `io.Copy` без буферизации всего файла в RAM. Просмотр и стриминг через `http.ServeContent` с поддержкой `Range`-запросов (`206 Partial Content`) для мгновенной перемотки видео и открытия текстовых файлов.
- **Превью изображений:** автоматическая генерация JPEG-миниатюр (до 320px по большей стороне) на чистом Go (`golang.org/x/image/draw`) с кэшированием на клиенте (`Cache-Control: private, max-age=86400`).
- **Docker-ready:** multi-stage `Dockerfile` (~15-20 МБ) и `docker-compose.yaml` для запуска одной командой и простого переезда на сервер 24/7.

## Стек

- Go 1.26, `chi/v5`
- PostgreSQL 16 (`pgx/v5`, `pgxpool`)
- `cleanenv` (YAML + переопределение через переменные окружения)
- `golang-jwt/jwt/v5`, `golang.org/x/crypto/bcrypt`, `golang.org/x/image`
- Docker, Docker Compose, Taskfile

## Архитектура проекта

- `cmd/server/main.go` — точка входа, ручной DI, graceful shutdown и роутинг.
- `internal/config/` — загрузка `config.yaml` и env-переменных через `cleanenv`.
- `internal/models/` — структуры домена (`User`, `Device`, `Folder`, `File`).
- `internal/repository/` — слой SQL-запросов к PostgreSQL.
- `internal/service/` — бизнес-логика, работа с диском, токенами и генерацией миниатюр.
- `internal/handler/` — HTTP-обработчики и `AuthMiddleware`.
- `migrations/` — идемпотентные SQL-миграции (`001_init.sql`, `002_thumbnails.sql`).
- `storage/` — оригиналы файлов и папка `thumbs/` с превью (в `.gitignore`).

## Быстрый запуск

Требуются Docker, Docker Compose и [Task](https://taskfile.dev/).

```bash
# 1. Перед первым запуском поменяйте auth.jwt_secret в config.yaml
openssl rand -hex 32

# 2. Собрать и поднять PostgreSQL + Go API, применить миграции
task

# 3. Проверить работу
curl http://localhost:8000/health
```

### Основные команды Taskfile

| Команда | Что делает |
| --- | --- |
| `task` / `task up` | Сборка и запуск всего стека в Docker + миграции |
| `task down` | Остановка контейнеров (данные сохраняются) |
| `task logs` | Просмотр логов Go-сервера |
| `task migrate` | Применить SQL-миграции |
| `task dev` | Поднять только PostgreSQL в Docker, а Go запустить локально |
| `task reset` | Полная остановка и удаление **всех** данных (том БД, локальный образ и `./storage`) |

## Конфигурация

Настройки задаются в `config.yaml` и могут переопределяться переменными окружения:

- `DATABASE_DSN` — строка подключения к PostgreSQL (в Docker автоматически подставляется `postgres:5432`).
- `STORAGE_ROOT_DIR` — путь к папке с файлами (в Docker: `/app/storage`).
- `AUTH_JWT_SECRET` — секретный ключ для подписи JWT.
- `AUTH_ACCESS_TTL` / `AUTH_REFRESH_TTL` — время жизни токенов (по умолчанию `15m` и `720h`).

Для стриминга длинных видео рекомендуется задать `server.write_timeout: 0s` (или увеличенное значение вроде `30m`).

## API (`/api/v1`)

### Авторизация и устройства

- `POST /api/v1/auth/register` — регистрация (`login`, `password`, `device_name`).
- `POST /api/v1/auth/login` — вход и выдача пары токенов для нового устройства.
- `POST /api/v1/auth/refresh` — обновление пары токенов по `refresh_token` (с ротацией).
- `GET /api/v1/devices` — список авторизованных устройств *(Bearer)*.
- `DELETE /api/v1/devices/{id}` — отзыв доступа у конкретного устройства *(Bearer)*.

### Папки и файлы *(требуют `Authorization: Bearer <access_token>`)*

- `GET /api/v1/items?folder_id=<uuid>` — содержимое папки (без `folder_id` — корень).
- `POST /api/v1/folders` — создать папку (`name`, `parent_id`).
- `PATCH /api/v1/folders/{id}/move` — переместить папку (`parent_id`).
- `DELETE /api/v1/folders/{id}` — удалить папку со всеми вложенными файлами и превью.
- `POST /api/v1/files` — загрузить файл (`multipart/form-data`: поля `file` и опционально `folder_id`).
- `GET /api/v1/files/{id}/download` — скачать файл (`Content-Disposition: attachment`).
- `GET /api/v1/files/{id}/stream` — стриминг видео/аудио/текста с поддержкой `Range` (`206 Partial Content`).
- `GET /api/v1/files/{id}/thumbnail` — получить JPEG-превью (для изображений с `has_thumbnail: true`).
- `PATCH /api/v1/files/{id}/move` — переместить файл (`folder_id`).
- `DELETE /api/v1/files/{id}` — удалить файл и его превью.

## Хранение данных и переезд на 24/7

При остановке через `task down` данные не удаляются: база хранится в именованном Docker-томе `pgdata`, а файлы — в директории `./storage`. Для переноса на постоянный сервер достаточно перенести папку проекта, содержимое `./storage` и сделать дамп PostgreSQL (`pg_dump` / `psql`).

## Планы развития

- Превью для видео через `ffmpeg`
- Защита от циклического переноса папки внутрь её собственной подпапки
- Настройка HTTPS и удалённого доступа (Tailscale / Caddy / Cloudflare Tunnel)
- Клиентские приложения для Android и Desktop
- OpenAPI / Swagger спецификация
