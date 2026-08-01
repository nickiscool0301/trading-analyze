FROM golang:1.24-bookworm AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/collector ./cmd/collector

FROM debian:bookworm-slim

RUN apt-get update \
	&& apt-get install -y --no-install-recommends chromium ca-certificates \
	&& rm -rf /var/lib/apt/lists/*
COPY --from=builder /out/collector /usr/local/bin/collector

ENTRYPOINT ["/usr/local/bin/collector"]
