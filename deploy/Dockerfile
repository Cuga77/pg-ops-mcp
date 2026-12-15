FROM golang:1.26.8-bookworm AS builder

WORKDIR /app
COPY go.mod go.sum* ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -buildvcs=false -ldflags="-s -w" -o /pg-ops-mcp ./cmd/mcp-server

FROM debian:bookworm-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --system --no-create-home --uid 10001 appuser

COPY --from=builder /pg-ops-mcp /usr/local/bin/pg-ops-mcp
USER appuser

ENTRYPOINT ["/usr/local/bin/pg-ops-mcp"]
