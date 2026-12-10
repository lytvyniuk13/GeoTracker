# Етап 1: компіляція Go-сервера
FROM golang:1.27-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /app/geo-server ./cmd/server

# Етап 2: легкий фінальний образ
FROM alpine:latest

RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app

COPY --from=builder /app/geo-server /app/geo-server
COPY --from=builder /app/web /app/web

EXPOSE 8080

CMD ["/app/geo-server"]