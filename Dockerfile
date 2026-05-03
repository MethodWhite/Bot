# Multi-stage Docker build for DarkMax IA Bot
# Build stage
FROM golang:1.25-alpine AS builder

RUN apk add --no-cache git ca-certificates

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o darkmax ./cmd/bot/

# Runtime stage
FROM alpine:latest

RUN apk add --no-cache ca-certificates tzdata && \
    adduser -D -g '' darkmax

WORKDIR /app
COPY --from=builder /app/darkmax .

USER darkmax

EXPOSE 8443

CMD ["./darkmax"]
