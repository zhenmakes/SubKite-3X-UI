# syntax=docker/dockerfile:1
# SubKite  Copyright (C) 2026  zhenmakes
# Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
# LicenseRef-PerryLink-AGPLNC-1.0).
# See LICENSE and NOTICE for the full terms.  No license is granted to
# Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

FROM golang:1.27-alpine AS go-build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY db/ db/
COPY api/ api/
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=false -o /out/subkite ./cmd/subkite

FROM alpine:3.23 AS app
COPY --from=go-build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
WORKDIR /app
COPY --from=go-build /out/subkite ./subkite
COPY LICENSE NOTICE ./
USER 65532:65532
# Seed a new SQLite volume with a directory owned by the app user.
WORKDIR /data
ENTRYPOINT ["/app/subkite"]
CMD ["all"]

FROM node:26-bookworm-slim AS vite-build
WORKDIR /src/web
COPY LICENSE NOTICE /src/
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN npm install -g "$(node -p "require('./package.json').packageManager")" \
    && pnpm install --frozen-lockfile
COPY web/index.html web/admin.html web/tsconfig.json web/vite.config.ts ./
COPY web/src/ src/
COPY web/public/ public/
RUN pnpm run build

FROM caddy:2-alpine AS web
COPY deploy/Caddyfile /etc/caddy/Caddyfile
COPY --from=vite-build /src/web/dist/ /srv/
ENV XDG_DATA_HOME=/tmp/caddy/data XDG_CONFIG_HOME=/tmp/caddy/config
USER 65532:65532
