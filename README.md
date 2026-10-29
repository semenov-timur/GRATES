# GRATES

**Game Results Aggregation & Test Execution Server** — серверная часть сервиса приёма результатов автотестов игровых сборок.

CI-сервер присылает отчёты о прогонах автотестов (JSON по HTTP), GRATES проверяет их, сохраняет в PostgreSQL, находит регрессии и нестабильные тесты, считает вердикт сборки и показывает всё это на веб-страницах.

> Курсовая работа по дисциплине «Разработка серверных частей интернет-ресурсов», РТУ МИРЭА.

## Требования

- Go 1.22+ (проект собирается на 1.27)
- Docker с Docker Compose
- `make` (необязательно — у каждой команды есть аналог без make, см. ниже)

## Быстрый старт

```sh
cp .env.example .env   # локальные настройки
make db                # поднять PostgreSQL 17 в Docker
make run               # запустить сервис; миграции применятся автоматически
```

Проверка:

```sh
curl -i localhost:8080/healthz
# HTTP/1.1 200 OK
# {"status":"ok"}
```

Остановка сервиса — `Ctrl+C`: он дождётся завершения текущих запросов и закроет соединения с БД.

### Если порт 5432 занят

Если на машине уже работает свой PostgreSQL, контейнер не сможет занять порт 5432. Укажите в `.env` свободный порт:

```sh
DB_PORT=5434
DATABASE_URL=postgres://grates:grates@localhost:5434/grates?sslmode=disable
```

## Отправка отчёта

```sh
curl -X POST -H 'Content-Type: application/json' \
     --data @docs/examples/report.json localhost:8080/api/v1/reports
```

Ответ `201 Created`:

```json
{"run_id":1,"build_id":1,"summary":{"total":4,"passed":2,"failed":1,"skipped":1},"verdict":"red"}
```

Повторная отправка того же прогона (сборка + платформа + конфигурация) вернёт `409` с `run_id` уже сохранённого прогона.

## Страницы

| Путь | Что показывает |
|---|---|
| `/builds` | Список сборок: номер, проект, ветка, платформы, пройдено/всего, вердикт |
| `/` | Перенаправляет на `/builds` |

## Команды

| Make | Без make | Что делает |
|---|---|---|
| `make db` | `docker compose up -d --wait db` | Поднять PostgreSQL |
| `make run` | `go run ./cmd/server` | Запустить сервис локально |
| `make up` | `docker compose up -d --build` | Поднять всё в Docker |
| `make down` | `docker compose down` | Остановить контейнеры |
| `make reset-db` | `docker compose down -v && docker compose up -d db` | Удалить данные БД и поднять заново |
| `make test` | `go test ./...` | Тесты (без БД) |
| `make test-integration` | `TEST_DATABASE_URL=… go test -count=1 ./...` | Тесты, включая репозиторий на настоящей БД (нужен `make db`) |
| `make lint` | `gofmt -l . && go vet ./...` | Проверки |

Без make переменные из `.env` нужно задать в окружении самостоятельно (или оставить значения по умолчанию).

## Конфигурация

| Переменная | По умолчанию | Назначение |
|---|---|---|
| `HTTP_ADDR` | `:8080` | Адрес сервиса |
| `DATABASE_URL` | `postgres://grates:grates@localhost:5432/grates?sslmode=disable` | Подключение к БД |
| `LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| `DB_PORT` | `5432` | Порт PostgreSQL на хосте (только для docker compose) |

## Структура

```
cmd/server/              точка входа, сборка зависимостей
internal/domain/         сущности и бизнес-правила
internal/usecase/        сценарии и порты (интерфейсы хранилища)
internal/adapter/httpapi JSON API для CI
internal/adapter/web     HTML-страницы
internal/adapter/postgres  репозитории на SQL
internal/infra/          конфиг, подключение к БД и миграции, HTTP-сервер
migrations/              SQL-миграции (встраиваются в бинарник)
web/                     шаблоны и CSS (встраиваются в бинарник)
docs/                    решения, отчёт, примеры, материалы курсовой
```

Архитектура — Clean Architecture; обоснование решений — в [docs/decisions.md](docs/decisions.md).
