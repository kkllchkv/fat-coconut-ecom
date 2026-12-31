# Этап 1: сборка. Этот образ с компилятором в итог не попадает.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -o /gateway ./cmd/gateway

# Этап 2: маленький образ с одной готовой программой.
FROM alpine:3.23
RUN adduser -D app
COPY --from=build /gateway /usr/local/bin/gateway
# Не root: если в сервисе найдут дыру, прав у взломщика будет меньше.
USER app
EXPOSE 8090
ENTRYPOINT ["gateway"]
