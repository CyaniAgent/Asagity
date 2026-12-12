# syntax=docker/dockerfile:1.10

# MIRROR is an informational marker set to cn by network-reaching-check.sh
ARG MIRROR=official
# GOPROXY sets the Go module proxy
ARG GOPROXY=https://proxy.golang.org,direct
# ALPINE_MIRROR sets the apk repository root
ARG ALPINE_MIRROR=https://dl-cdn.alpinelinux.org/alpine
# NPM_REGISTRY sets the pnpm/npm registry
ARG NPM_REGISTRY=https://registry.npmjs.org
# NUGET_SOURCE sets the NuGet v3 source
ARG NUGET_SOURCE=https://api.nuget.org/v3/index.json
# GO_BASE_IMAGE overrides the Go builder image (e.g. docker.1ms.run/library/golang:...)
ARG GO_BASE_IMAGE=golang:1.27.5-alpine
# NODE_BASE_IMAGE overrides the Node builder image
ARG NODE_BASE_IMAGE=node:26-alpine
# DOTNET_SDK_IMAGE overrides the .NET SDK image
ARG DOTNET_SDK_IMAGE=mcr.microsoft.com/dotnet/sdk:10.0.116-alpine
# DOTNET_ASPNET_IMAGE overrides the .NET runtime image
# 10.0.16 includes the CVE-2026-128145 fix (JSON/CBOR CPU DoS).
ARG DOTNET_ASPNET_IMAGE=mcr.microsoft.com/dotnet/aspnet:10.0.16-alpine

# ===============================================
# Stage 1: Build Backend (Go Verse Engine :2048)
# ===============================================
# Go 1.27.5 (security fix for GO-2026-7038 in encoding/json, 2026-12-08).
# All dependencies are pure Go (modernc/glebarez sqlite), so CGO is disabled
# and no C compiler is needed.
FROM ${GO_BASE_IMAGE} AS builder-backend

ARG ALPINE_MIRROR=https://dl-cdn.alpinelinux.org/alpine
ARG GOPROXY=https://proxy.golang.org,direct

WORKDIR /build/engine

RUN sed -i "s@https://dl-cdn.alpinelinux.org/alpine@${ALPINE_MIRROR}@g" /etc/apk/repositories \
 && apk add --no-cache git make

ENV GOPROXY=${GOPROXY}

COPY core/src/Verse.Engine/go.mod core/src/Verse.Engine/go.sum ./
RUN go mod download

COPY core/src/Verse.Engine/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/verse-engine ./cmd/verse-engine

# ===============================================
# Stage 2: Build Service Modules (.NET :2050)
# The .NET layer is a first-class system service / App integration host,
# not an optional API sidecar.
# ===============================================
# .NET 10 LTS line (latest patch 10.0.15, 2026-11-10). Code targets net10.0.
FROM ${DOTNET_SDK_IMAGE} AS builder-api

ARG NUGET_SOURCE=https://api.nuget.org/v3/index.json

WORKDIR /build

COPY global.json ./
COPY core/src/ ./src/
RUN dotnet publish src/Verse.Api/Verse.Api.csproj -c Release \
    --source "${NUGET_SOURCE}" -o /out/api

# ===============================================
# Stage 3: Build Frontend (Vite / BuildX)
# ===============================================
# Node.js 26 LTS (v26.14.0, 2026-11-30)
FROM ${NODE_BASE_IMAGE} AS builder-frontend

ARG ALPINE_MIRROR=https://dl-cdn.alpinelinux.org/alpine
ARG NPM_REGISTRY=https://registry.npmjs.org

WORKDIR /build/frontend

RUN sed -i "s@https://dl-cdn.alpinelinux.org/alpine@${ALPINE_MIRROR}@g" /etc/apk/repositories

ENV npm_config_registry=${NPM_REGISTRY}

RUN corepack enable && corepack prepare pnpm@latest --activate

# pnpm-workspace.yaml carries allowBuilds (esbuild / @swc/core / sharp /
# @parcel/watcher); it must be present before install or pnpm 10+ blocks
# dependency build scripts and vite ends up without its native binary.
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile

COPY web/ ./
RUN pnpm build

# ===============================================
# Stage 4: Production Runtime
# ASP.NET Alpine base supplies the .NET runtime; Nginx serves the SPA.
# ===============================================
FROM ${DOTNET_ASPNET_IMAGE} AS runtime

ARG ALPINE_MIRROR=https://dl-cdn.alpinelinux.org/alpine

RUN sed -i "s@https://dl-cdn.alpinelinux.org/alpine@${ALPINE_MIRROR}@g" /etc/apk/repositories \
 && apk add --no-cache \
    ca-certificates \
    tzdata \
    bash \
    curl \
    nginx

RUN mkdir -p /app/backend /app/api /app/frontend /app/storage

COPY --from=builder-backend /out/verse-engine /app/backend/verse-engine
COPY .env.example /app/backend/.env.example
COPY --from=builder-api /out/api /app/api

# Vite/BuildX emits dist/ (not Nuxt's .output/). Public assets including
# manifest.json, sw.js, offline.html and icons/ are copied into dist by Vite.
COPY --from=builder-frontend /build/frontend/dist /app/frontend

RUN mkdir -p /etc/nginx/http.d /etc/nginx/ssl

RUN cat > /etc/nginx/http.d/default.conf << 'EOF'
server {
    listen 2000;
    server_name _;
    root /app/frontend;
    index index.html;
    charset utf-8;
    client_max_body_size 100M;

    gzip on;
    gzip_types text/plain text/css application/json application/javascript text/xml application/xml application/xml+rss text/javascript;
    gzip_min_length 1000;

    # PWA manifest: serve with a JSON MIME type (no redirect, no credentials).
    # HTTPS is REQUIRED for installability outside localhost — terminate TLS
    # at an ingress/reverse proxy until this server is configured with certs.
    location = /manifest.json {
        types { }
        default_type application/manifest+json;
        try_files $uri =404;
    }

    # Service worker: never cache the worker itself; allow root scope.
    location = /sw.js {
        add_header Cache-Control "no-cache, no-store, must-revalidate";
        add_header Service-Worker-Allowed "/";
        try_files $uri =404;
    }

    # Frontend static files
    location / {
        try_files $uri $uri/ /index.html;
    }

    # API proxy to Go Verse Engine (:2048)
    location /api/ {
        proxy_pass http://127.0.0.1:2048/;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_connect_timeout 60s;
        proxy_send_timeout 60s;
        proxy_read_timeout 60s;
    }

    # .NET system services / App integration host (:2050), same-origin alias
    # matching the Vite dev proxy (`/api-net` -> 2050/api).
    location /api-net/ {
        proxy_pass http://127.0.0.1:2050/api/;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }

    # Health check endpoints
    location /healthz {
        proxy_pass http://127.0.0.1:2048/healthz;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
    }

    location /healthz-api {
        proxy_pass http://127.0.0.1:2050/healthz;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
    }
}
EOF

RUN cat > /app/start.sh << 'EOF'
#!/bin/bash
set -e

cd /app/backend

if [ -f .env ]; then
    export $(cat .env | grep -v '^#' | xargs)
fi

NGINX_PID=""

./verse-engine &
ENGINE_PID=$!

# System services / App integration host (.NET :2050)
dotnet /app/api/Verse.Api.dll &
API_PID=$!

# Compose sets `init: true`; forward TERM/INT to every child so no process
# is orphaned when the container is stopped.
trap 'kill "$ENGINE_PID" "$API_PID" "$NGINX_PID" 2>/dev/null || true' TERM INT

echo "Waiting for backend to be ready..."
for i in $(seq 1 30); do
    if curl -sf http://localhost:2048/healthz > /dev/null 2>&1; then
        echo "Backend is ready"
        break
    fi
    sleep 1
done

# Start Nginx on port 2000 (frontend) and keep PID 1 alive on wait.
nginx -g "daemon off;" &
NGINX_PID=$!
wait "$NGINX_PID"
EOF
RUN chmod +x /app/start.sh

WORKDIR /app
ENV PATH="/app/backend:${PATH}" \
    HOME=/app \
    TZ=Asia/Shanghai

EXPOSE 2000 2048 2050

HEALTHCHECK --interval=30s --timeout=10s --start-period=10s --retries=3 \
    CMD curl -sf http://localhost:2048/healthz || exit 1

CMD ["/app/start.sh"]
