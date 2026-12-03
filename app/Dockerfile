# Stage 1: Base (quay.io/projectquay/golang:1.26 — shared by test & builder stages)
FROM --platform=$BUILDPLATFORM quay.io/projectquay/golang:1.26 AS base

WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
  go mod download

COPY . .

# Stage 2: Unit tests (used by `make test` via --target test — identical locally & in CI)
FROM base AS test
RUN --mount=type=cache,target=/go/pkg/mod \
  --mount=type=cache,target=/root/.cache/go-build \
  go test -v ./...

# Stage 3: Builder (native Go cross-compile)
FROM base AS builder

ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=v0.0.0

RUN --mount=type=cache,target=/go/pkg/mod \
  --mount=type=cache,target=/root/.cache/go-build \
  mkdir -p /out /export && \
  EXT=""; [ "${TARGETOS}" = "windows" ] && EXT=".exe"; \
  CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
  go build -trimpath -ldflags "-s -w -X kbot/cmd.appVersion=${VERSION}" \
  -o /out/kbot . && \
  cp /out/kbot "/export/kbot-${VERSION}-${TARGETOS}-${TARGETARCH}${EXT}"

# Stage 3.1: Binary export stage (used by `make build` with --target binary --output)
FROM scratch AS binary
COPY --from=builder /export/ /

# Stage 3.2: Minimal distroless runtime (default final stage for `make image`)
FROM gcr.io/distroless/static-debian13:nonroot AS runtime
WORKDIR /app
COPY --from=builder /out/kbot /app/kbot
USER nonroot:nonroot
ENTRYPOINT ["/app/kbot", "start"]
