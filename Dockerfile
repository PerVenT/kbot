# ==========================================
# Stage 1: Builder
# ==========================================
FROM --platform=$BUILDPLATFORM quay.io/projectquay/golang:1.26 AS builder
ARG TARGETOS
ARG TARGETARCH
ARG VERSION=v0.0.0
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download -x
# RUN apk add --no-cache make
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    make build TARGETOS=${TARGETOS} TARGETARCH=${TARGETARCH} VERSION=${VERSION} && \
    mv kbot-*-${TARGETOS}-${TARGETARCH} kbot
# ==========================================
# Stage 2: Final
# ==========================================
FROM gcr.io/distroless/static-debian13
USER nonroot:nonroot
WORKDIR /app
COPY --from=builder /src/kbot .
COPY --from=alpine:latest /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
ENTRYPOINT ["./kbot", "start"]
