# Cadence — single-image build: Go API + embedded React build.
# The container runs migrations on startup, then serves the app.

ARG HTTP_PROXY
ARG HTTPS_PROXY
ARG GOPROXY=https://goproxy.cn,https://proxy.golang.org,direct
ARG NPM_CONFIG_REGISTRY=https://registry.npmmirror.com

# ---------- 1. Backend ----------
FROM golang:1.26-alpine AS backend
ARG HTTP_PROXY
ARG HTTPS_PROXY
ARG GOPROXY
ENV HTTP_PROXY=${HTTP_PROXY} HTTPS_PROXY=${HTTPS_PROXY} GOPROXY=${GOPROXY}
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY pkg/ ./pkg/
COPY db/ ./db/
RUN CGO_ENABLED=0 go build -o /out/api ./cmd/api \
 && CGO_ENABLED=0 go build -o /out/migrate ./cmd/migrate \
 && CGO_ENABLED=0 go build -o /out/createuser ./cmd/createuser

# ---------- 2. Frontend ----------
FROM node:22-alpine AS frontend
ARG HTTP_PROXY
ARG HTTPS_PROXY
ARG NPM_CONFIG_REGISTRY
ENV HTTP_PROXY=${HTTP_PROXY} HTTPS_PROXY=${HTTPS_PROXY} NPM_CONFIG_REGISTRY=${NPM_CONFIG_REGISTRY}
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
COPY api/ ../api/
RUN npm run generate && npm run build

# ---------- 3. Runtime ----------
FROM alpine:3.21
RUN apk add --no-cache ca-certificates curl && adduser -D -u 10001 cadence
WORKDIR /app
COPY --from=backend /out/api /app/api
COPY --from=backend /out/migrate /app/migrate
COPY --from=backend /out/createuser /app/createuser
COPY --from=frontend /web/dist /app/web/dist
COPY db/migrations /app/db/migrations

USER cadence
ENV CADENCE_HTTP_ADDR=:8080 \
    CADENCE_WEB_DIST=/app/web/dist
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s \
  CMD curl -fsS http://localhost:8080/healthz || exit 1

# Run migrations then start the API.
ENTRYPOINT ["/bin/sh", "-c", "/app/migrate up && exec /app/api"]
