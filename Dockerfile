# syntax=docker/dockerfile:1.7

FROM golang:1.25-alpine AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/web ./cmd/web

FROM alpine:3.22
WORKDIR /app

RUN addgroup -S app && adduser -S -G app app \
    && apk add --no-cache ca-certificates tzdata

COPY --from=builder /out/web /app/web
COPY migrations /app/migrations
COPY templates /app/templates
COPY static /app/static

USER app
EXPOSE 4000

CMD ["/app/web"]
