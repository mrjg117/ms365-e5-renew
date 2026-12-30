# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM node:26-alpine AS frontend
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0
WORKDIR /src
RUN npm install -g corepack && corepack enable
COPY web/package.json web/pnpm-lock.yaml ./web/
RUN pnpm --dir web install --frozen-lockfile
COPY web/ ./web/
RUN pnpm --dir web build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/embed.go ./web/embed.go
COPY web/dist/.gitkeep ./web/dist/.gitkeep
COPY --from=frontend /src/web/dist ./web/dist
ARG VERSION=dev
ARG COMMIT=
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
        -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
        -o /out/ms365-e5-renew ./cmd/ms365-e5-renew; \
    mkdir -p /data

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=builder /out/ms365-e5-renew /ms365-e5-renew
# Reads ADMIN_TOKEN and ENCRYPTION_KEY from the environment. Mount another
# file over it to change other settings.
COPY docker/config.yaml /config/config.yaml
COPY --from=builder --chown=65532:65532 /data /data
WORKDIR /data
VOLUME ["/data"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/ms365-e5-renew", "healthcheck"]
ENTRYPOINT ["/ms365-e5-renew"]
CMD ["run", "-c", "/config/config.yaml"]
