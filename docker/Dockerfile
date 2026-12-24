FROM golang:1.26-bookworm AS builder
WORKDIR /src
COPY go.mod *.go ./
RUN CGO_ENABLED=0 go build -trimpath -o /mevless .
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends iproute2 iputils-ping netcat-openbsd && rm -rf /var/lib/apt/lists/*
COPY --from=builder /mevless /usr/local/bin/mevless
COPY docker/start.sh /start.sh
ENTRYPOINT ["/bin/sh","/start.sh"]
