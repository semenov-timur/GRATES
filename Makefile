# Переменные из .env (если файл есть) попадают в окружение команд,
# поэтому `make run` подхватывает локальные настройки.
-include .env
export

.PHONY: db run up down reset-db test lint

db: ## Поднять PostgreSQL
	docker compose up -d --wait db

run: ## Запустить сервис локально
	go run ./cmd/server

up: ## Поднять всё в Docker
	docker compose up -d --build

down: ## Остановить контейнеры
	docker compose down

reset-db: ## Удалить данные БД и поднять её заново
	docker compose down -v
	docker compose up -d --wait db

test: ## Тесты
	go test ./...

lint: ## gofmt и go vet
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "Не отформатированы gofmt:"; echo "$$out"; exit 1; fi
	go vet ./...
