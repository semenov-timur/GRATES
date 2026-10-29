# Этап 1: сборка. Образ с Go нужен только здесь и в итоговый не попадает.
FROM golang:1.27-alpine AS build
WORKDIR /src

# Сначала только go.mod/go.sum: слой с зависимостями кэшируется
# и не пересобирается при каждом изменении кода.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# CGO_ENABLED=0 — статический бинарник, которому не нужна libc в образе.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

# Этап 2: минимальный образ без shell и пакетного менеджера, от непривилегированного пользователя.
# Миграции, шаблоны, CSS и часовые пояса уже встроены в бинарник.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/server /server
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/server"]
