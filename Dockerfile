# syntax=docker/dockerfile:1

# 1. Web UI (architecture independent, built once on the build machine)
FROM --platform=$BUILDPLATFORM node:22-alpine AS ui
WORKDIR /src/ui
COPY ui/package.json ui/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY ui/ ./
RUN npm run build

# 2. Go server, cross-compiled to the target architecture (pure Go, no cgo)
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS server
ARG TARGETOS TARGETARCH
ARG VERSION=dev
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=ui /src/server/internal/web/dist ./internal/web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/meshdeck ./cmd/meshdeck
RUN mkdir -p /out/data /out/tmp && chmod 1777 /out/tmp

# 3. Runtime
FROM scratch
COPY --from=server /out/meshdeck /meshdeck
COPY --from=server --chown=1000:1000 /out/data /data
COPY --from=server /out/tmp /tmp
USER 1000:1000
ENV MESHDECK_LISTEN=:8080 MESHDECK_DATA=/data
EXPOSE 8080
VOLUME /data
ENTRYPOINT ["/meshdeck"]
