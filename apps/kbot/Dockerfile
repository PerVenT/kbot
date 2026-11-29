# Stage 1: Builder (quay.io/projectquay/golang:1.26 — avoids Docker Hub rate limits)
FROM quay.io/projectquay/golang:1.26 AS builder

ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=v0.0.0

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags "-s -w -X kbot/cmd.appVersion=${VERSION}" \
    -o /out/kbot .

# Stage 2: Minimal distroless runtime (non-root, includes ca-certificates)
FROM gcr.io/distroless/static-debian13:nonroot
WORKDIR /app
COPY --from=builder /out/kbot /app/kbot
USER nonroot:nonroot
ENTRYPOINT ["/app/kbot", "start"]
