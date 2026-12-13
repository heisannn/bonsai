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
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/${SERVICE} && \
    mkdir -p /out/data

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build --chown=65532:65532 /out/data /data
COPY --from=build /out/server /usr/local/bin/server
USER nonroot:nonroot
ENV LISTEN_ADDR=:8080 DATA_DIR=/data
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 \
    CMD ["/usr/local/bin/server", "-healthcheck"]
ENTRYPOINT ["/usr/local/bin/server"]
