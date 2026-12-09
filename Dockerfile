# syntax=docker/dockerfile:1
# Builds one bonsai service: docker build --build-arg SERVICE=osu .
# SERVICE is one of: bancho, osu, beatmaps, avatars, assets, api.

FROM golang:1.27-trixie AS build
ARG SERVICE
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    test -n "$SERVICE" && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/${SERVICE}

FROM debian:trixie-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata wget \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --system bonsai \
    && useradd --system --gid bonsai --no-create-home bonsai \
    && mkdir -p /data && chown bonsai:bonsai /data
COPY --from=build /out/server /usr/local/bin/server
USER bonsai
ENV LISTEN_ADDR=:8080 DATA_DIR=/data
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/server"]
