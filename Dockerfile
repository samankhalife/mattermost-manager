# syntax=docker/dockerfile:1.7
FROM golang:1.25-bookworm AS build
WORKDIR /src

ARG GOPROXY=direct
ENV GOPROXY=${GOPROXY}

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    set -eu; \
    mkdir -p /out; \
    for target in api worker ingester processor cli schema-validate; do \
      CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o "/out/${target}" "./cmd/${target}"; \
    done

FROM debian:bookworm-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata \
    && groupadd --system --gid 65532 nonroot \
    && useradd --system --uid 65532 --gid 65532 --home-dir /app --shell /usr/sbin/nologin nonroot \
    && rm -rf /var/lib/apt/lists/*

COPY --from=build --chown=nonroot:nonroot /out/ /app/bin/

USER nonroot:nonroot
WORKDIR /app
ENV TZ=UTC
EXPOSE 8080
ENTRYPOINT ["/app/bin/api"]
