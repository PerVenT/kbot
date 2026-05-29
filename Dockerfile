# ==========================================
# Stage 1: Builder
# ==========================================
FROM --platform=$BUILDPLATFORM quay.io/projectquay/golang:1.26 AS builder
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
# RUN apk add --no-cache make
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    make build TARGETOS=${TARGETOS} TARGETARCH=${TARGETARCH} && \
    mv kbot-*-${TARGETOS}-${TARGETARCH} kbot
# ==========================================
# Stage 2: Final
# ==========================================
FROM scratch
WORKDIR /app
COPY --from=builder /src/kbot .
COPY --from=alpine:latest /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
ENTRYPOINT ["./kbot", "start"]
