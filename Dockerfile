# syntax=docker/dockerfile:1

FROM golang:1.26.11-alpine@sha256:ae52b5bc6ed045a9ed26ab03dc19327a802a9cc9aa8b27ed57f5c6b60579b0bb AS builder

WORKDIR /src

# --upgrade pulls patched packages from the 3.21 repo even when the pinned base
# digest predates the fix. Re-pinning the base image supersedes this.
# CVE-2026-75804, CVE-2026-84782: libssl3/libcrypto3 >= 3.3.7-r2
# CVE-2026-107891: musl/musl-utils >= 1.2.5-r12
RUN apk add --no-cache --upgrade ca-certificates libssl3 libcrypto3 musl musl-utils git

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG APP_NAME=platform-gincommon
RUN mkdir -p /out && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/${APP_NAME} ./cmd/server

# TODO: alpine 3.21 reaches end of support around Nov 2026 — move to a current
# alpine release and re-pin with `make pin-base-images` (Dependabot version
# updates are disabled, so this is manual).
FROM alpine:3.21@sha256:bc21487101ae47172509130ee1092cc273a831968d64b617776d1f69c81e42ab

# --upgrade pulls patched packages from the 3.21 repo even when the pinned base
# digest predates the fix. Re-pinning the base image supersedes this.
# CVE-2026-75804, CVE-2026-84782: libssl3/libcrypto3 >= 3.3.7-r2
# CVE-2026-107891: musl/musl-utils >= 1.2.5-r12
RUN apk add --no-cache --upgrade ca-certificates libssl3 libcrypto3 musl musl-utils busybox busybox-binsh ssl_client

WORKDIR /app

ARG APP_NAME=platform-gincommon
ARG BUILD_VERSION=unknown
COPY --from=builder /out/${APP_NAME} ./server

ENV APP_NAME=${APP_NAME} \
    APP_ENV=prod \
    APP_PORT=8080 \
    BUILD_VERSION=${BUILD_VERSION}

EXPOSE 8080

# Verify the HTTP server is responding before declaring the container healthy.
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD wget -qO- "http://localhost:${APP_PORT}/health" || exit 1

USER nobody

ENTRYPOINT ["./server"]
