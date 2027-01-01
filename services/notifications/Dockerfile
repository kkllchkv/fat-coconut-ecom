# Этап 1: сборка. Этот образ с компилятором в итог не попадает.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY . .
# Кеш компилятора общий для всех сервисов: что собрал один, другой уже не собирает.
# locked пускает к нему по одному, поэтому сервисы собираются по очереди и не занимают всю память.
RUN --mount=type=cache,target=/go/pkg/mod,sharing=locked \
    --mount=type=cache,target=/root/.cache/go-build,sharing=locked \
    CGO_ENABLED=0 go build -p 2 -o /notifications ./cmd/notifications

# Этап 2: маленький образ с одной готовой программой.
FROM alpine:3.23
RUN adduser -D app
COPY --from=build /notifications /usr/local/bin/notifications
# Не root: если в сервисе найдут дыру, прав у взломщика будет меньше.
USER app
EXPOSE 8084
ENTRYPOINT ["notifications"]
