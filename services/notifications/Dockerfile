# Этап 1: сборка. Этот образ с компилятором в итог не попадает.
FROM golang:1.27-alpine AS build
WORKDIR /src
# Зависимости отдельно от кода: пока go.mod не изменился, Docker берёт их из кеша.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /notifications ./cmd/notifications

# Этап 2: маленький образ с одной готовой программой.
FROM alpine:3.23
RUN adduser -D app
COPY --from=build /notifications /usr/local/bin/notifications
# Не root: если в сервисе найдут дыру, прав у взломщика будет меньше.
USER app
EXPOSE 8084
ENTRYPOINT ["notifications"]
