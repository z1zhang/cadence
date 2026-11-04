# SubTrack — single-image build: Go API + embedded React build.
# The container runs migrations on startup, then serves the app.

# ---------- 1. Backend ----------
FROM golang:1.26-alpine AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ internal/ pkg/ db/ ./
RUN CGO_ENABLED=0 go build -o /out/api ./cmd/api \
 && CGO_ENABLED=0 go build -o /out/migrate ./cmd/migrate

# ---------- 2. Frontend ----------
FROM node:22-alpine AS frontend
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
COPY api/ ../api/
RUN npm run generate && npm run build

# ---------- 3. Runtime ----------
FROM alpine:3.21
RUN apk add --no-cache ca-certificates curl && adduser -D -u 10001 subtrack
WORKDIR /app
COPY --from=backend /out/api /app/api
COPY --from=backend /out/migrate /app/migrate
COPY --from=frontend /web/dist /app/web/dist
COPY db/migrations /app/db/migrations

USER subtrack
ENV SUBTRACK_HTTP_ADDR=:8080 \
    SUBTRACK_WEB_DIST=/app/web/dist
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s \
  CMD curl -fsS http://localhost:8080/healthz || exit 1

# Run migrations then start the API.
ENTRYPOINT ["/bin/sh", "-c", "/app/migrate -url \"$SUBTRACK_DATABASE_URL\" up && exec /app/api"]
