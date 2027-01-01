# Этап 1: сборка. Этот образ с компилятором в итог не попадает.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY . .
# Кеш компилятора общий для всех сервисов: что собрал один, другой уже не собирает.
# locked пускает к нему по одному, поэтому сервисы собираются по очереди и не занимают всю память.
RUN --mount=type=cache,target=/go/pkg/mod,sharing=locked \
    --mount=type=cache,target=/root/.cache/go-build,sharing=locked \
    CGO_ENABLED=0 go build -p 2 -o /out/ ./cmd/...

# Этап 2: маленький образ с одной готовой программой.
FROM alpine:3.23
RUN adduser -D app
# Здесь и сервис, и тестовый курьер: у них общий контракт gRPC.
COPY --from=build /out/ /usr/local/bin/
# Не root: если в сервисе найдут дыру, прав у взломщика будет меньше.
USER app
EXPOSE 8085 50051
ENTRYPOINT ["delivery"]
