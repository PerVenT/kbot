# ==========================================
# Stage 1: Builder
# ==========================================
FROM golang:1.26.3 AS builder
WORKDIR /src
COPY . .
RUN make build
# ==========================================
# Stage 2: Final
# ==========================================
FROM scratch
WORKDIR /app
COPY --from=builder /src/kbot .
COPY --from=alpine:latest /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
ENTRYPOINT ["./kbot", "start"]
