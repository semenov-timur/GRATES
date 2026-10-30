# GRATES

**Game Results Aggregation & Test Execution Server** — серверная часть сервиса приёма результатов автотестов игровых сборок.

CI-сервер присылает отчёты о прогонах автотестов (JSON по HTTP), GRATES проверяет их, сохраняет в PostgreSQL, находит регрессии и нестабильные тесты, считает вердикт сборки и показывает всё это на веб-страницах.

> Курсовая работа по дисциплине «Разработка серверных частей интернет-ресурсов», РТУ МИРЭА.

![Страница сборки](docs/screenshots/build.png)

Другие снимки: [список сборок](docs/screenshots/builds.png), [матрица платформ](docs/screenshots/matrix.png), [история теста](docs/screenshots/test.png), [нестабильные тесты](docs/screenshots/flaky.png), [прогон](docs/screenshots/run.png), [телефон](docs/screenshots/mobile.png). Схемы архитектуры — в [docs/diagrams](docs/diagrams), сценарий демонстрации — в [docs/demo.md](docs/demo.md).

## Требования

- Go 1.22+ (проект собирается на 1.27)
- Docker с Docker Compose
- `make` (необязательно — у каждой команды есть аналог без make, см. ниже)

## Быстрый старт

Всё в Docker одной командой:

```sh
docker compose up -d --build   # или make up: PostgreSQL 17 + сервис
make emulate                   # наполнить данными (go run ./cmd/ci-emulator)
open http://localhost:8080/builds
```

Для разработки — БД в Docker, сервис локально:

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
{"run_id":1,"build_id":1,"summary":{"total":4,"passed":2,"failed":1,"skipped":1},"verdict":"red",
 "analysis":{"regressions":["Level1.PlayerCanFinish"],"flaky":[],"still_failing":[],"fixed":[]}}
```

### Отчёт в формате JUnit XML

JUnit XML выдают почти все инструменты запуска тестов. Сведений о сборке в этом формате нет, поэтому они передаются параметрами запроса с теми же именами, что и поля JSON:

```sh
curl -X POST -H 'Content-Type: application/xml' \
     --data-binary @docs/examples/junit.xml \
     'localhost:8080/api/v1/reports?project=SpaceRacer&branch=main&build_number=1235&platform=PS5&config=Development'
```

Необязательно: `started_at`, `finished_at` (RFC 3339). Ответ и анализ — такие же, как у JSON-отчёта; история у обоих форматов общая.

| JUnit XML | Отчёт |
|---|---|
| `classname` + `name` | Имя теста: `Boot` + `MainMenuOpens` → `Boot.MainMenuOpens` |
| `time` (секунды) | `duration_ms` |
| `<failure>`, `<error>` | `failed`; `message` и текст элемента — текст ошибки |
| `<skipped>` | `skipped` |

Лишние элементы и атрибуты игнорируются, кодировка — только UTF-8. Время начала берётся только из параметров: атрибут `timestamp` часовой пояс обычно не содержит.

### Анализ и вердикт

Каждый результат классифицируется по истории того же теста на той же ветке, платформе и конфигурации (последние `HISTORY_WINDOW` сборок):

| Классификация | Когда |
|---|---|
| `flaky` | Не меньше `FLAKY_MIN_RUNS` прогонов и `FLAKY_MIN_FLIPS` переключений passed↔failed |
| `regression` | Упал, а раньше проходил (или это первый запуск) |
| `still_failing` | Упал и в предыдущий раз |
| `fixed` | Прошёл после падения |
| `stable` / `skipped` | Всё остальное / пропущен |

Вердикт прогона: `green` — падений нет; `yellow` — падают только `flaky`; `red` — есть настоящее падение. Вердикт сборки — худший из её прогонов.

Ошибки приходят в едином формате:

```json
{"error":{"code":"validation_failed","message":"Отчёт не прошёл проверку",
  "details":[{"field":"results[1].status","message":"допустимые значения: passed, failed, skipped"}]}}
```

| Код | `error.code` | Когда |
|---|---|---|
| 400 | `invalid_json` | Некорректный JSON, неизвестное поле, неверный тип |
| 400 | `invalid_xml` | Некорректный XML, чужой корневой элемент, неверный `time`, кодировка не UTF-8 |
| 400 | `validation_failed` | Нарушены правила проверки (все нарушения — в `details`) |
| 409 | `run_already_exists` | Прогон (сборка + платформа + конфигурация) уже принят; `run_id` существующего — в ответе |
| 413 | `payload_too_large` | Тело больше `MAX_REPORT_BYTES` |
| 415 | `unsupported_media_type` | `Content-Type` не `application/json`, `application/xml` или `text/xml` |
| 500 | `internal` | Внутренняя ошибка (подробности — в журнале сервиса) |

## Имитатор CI

Вместо настоящего CI данные генерирует имитатор: 30 сборок × 4 платформы, ~40 тестов, с подложенными проблемами (регрессия, нестабильный тест, падение только на одной платформе).

```sh
make run        # в одном терминале
make emulate    # в другом: отправить отчёты
make emulate ARGS="-builds 5 -start 31 -platforms PC,PS5 -seed 7"
```

| Флаг | По умолчанию | Назначение |
|---|---|---|
| `-url` | `http://localhost:8080` | Адрес сервиса |
| `-project`, `-branch`, `-config` | `SpaceRacer`, `main`, `Development` | Проект, ветка, конфигурация |
| `-builds`, `-start` | `30`, `1` | Сколько сборок и с какого номера |
| `-platforms` | `PC,PS5,XboxSeries,Switch` | Платформы через запятую |
| `-seed` | `42` | Одинаковый seed — одинаковые данные |
| `-delay` | `0` | Пауза между отчётами, например `200ms` |

Повторный запуск безопасен: уже принятые прогоны получат ответ 409, и имитатор продолжит работу.

## Страницы

| Путь | Что показывает |
|---|---|
| `/builds` | Список сборок с фильтрами по проекту и ветке, по 20 на страницу |
| `/builds/{id}` | Сборка: карточки прогонов по платформам, упавшие тесты с текстом ошибки |
| `/runs/{id}` | Прогон: все результаты, фильтр по статусу (`?status=failed`) |
| `/tests/{id}` | История теста: последние 30 результатов на каждой платформе, последние падения |
| `/builds/{id}/matrix` | Матрица «тест × платформа»; сверху — тесты, которые где-то прошли, а где-то упали; `?only=diff` — только различия |
| `/flaky` | Нестабильные тесты: flaky-score, число переключений, последние результаты |
| `/` | Перенаправляет на `/builds` |

## Команды

| Make | Без make | Что делает |
|---|---|---|
| `make db` | `docker compose up -d --wait db` | Поднять PostgreSQL |
| `make run` | `go run ./cmd/server` | Запустить сервис локально |
| `make up` | `docker compose up -d --build` | Поднять всё в Docker |
| `make down` | `docker compose down` | Остановить контейнеры |
| `make emulate` | `go run ./cmd/ci-emulator` | Наполнить сервис данными через имитатор CI |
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
| `APP_TIMEZONE` | `Europe/Moscow` | Часовой пояс для дат на страницах |
| `MAX_REPORT_BYTES` | `10485760` | Лимит тела запроса (10 МБ) |
| `HISTORY_WINDOW` | `10` | Сколько предыдущих сборок учитывать при анализе |
| `FLAKY_MIN_RUNS` | `5` | Минимум прогонов, чтобы признать тест нестабильным |
| `FLAKY_MIN_FLIPS` | `3` | Минимум переключений passed↔failed для нестабильности |
| `DB_PORT` | `5432` | Порт PostgreSQL на хосте (только для docker compose) |
| `APP_PORT` | `8080` | Порт сервиса на хосте (только для docker compose) |

## Структура

```
cmd/server/              точка входа, сборка зависимостей
cmd/ci-emulator/         имитатор CI (CLI)
internal/domain/         сущности и бизнес-правила
internal/usecase/        сценарии и порты (интерфейсы хранилища)
internal/adapter/httpapi API для CI (JSON и JUnit XML)
internal/adapter/web     HTML-страницы
internal/adapter/postgres  репозитории на SQL
internal/emulator/       генератор отчётов для имитатора
internal/infra/          конфиг, подключение к БД и миграции, HTTP-сервер
migrations/              SQL-миграции (встраиваются в бинарник)
web/                     шаблоны и CSS (встраиваются в бинарник)
docs/                    отчёт, решения, схемы, снимки экрана, примеры, сценарий демо
```

Архитектура — Clean Architecture; обоснование решений — в [docs/decisions.md](docs/decisions.md).
