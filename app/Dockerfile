# Stage 1: Builder (quay.io/projectquay/golang:1.26 — native Go cross-compile, no QEMU needed)
FROM --platform=$BUILDPLATFORM quay.io/projectquay/golang:1.26 AS builder

ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=v0.0.0

WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags "-s -w -X kbot/cmd.appVersion=${VERSION}" \
    -o /out/kbot .

# Stage 2: Binary export stage (used by `make build|linux|arm|macos|windows` with --target binary --output)
FROM scratch AS binary
ARG BIN_NAME=kbot
COPY --from=builder /out/kbot /${BIN_NAME}

# Stage 3: Minimal distroless runtime (default final stage for `make image`)
FROM gcr.io/distroless/static-debian13:nonroot AS runtime
WORKDIR /app
COPY --from=builder /out/kbot /app/kbot
USER nonroot:nonroot
ENTRYPOINT ["/app/kbot", "start"]
