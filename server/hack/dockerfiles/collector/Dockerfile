FROM golang:1.26 AS builder

COPY . /src
WORKDIR /src

# Build collector binary
RUN GOTOOLCHAIN=auto GOPRIVATE="github.com/langgenius" make binary WHAT=collector

FROM ubuntu:24.04

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    netbase \
    && rm -rf /var/lib/apt/lists/ \
    && apt-get autoremove -y && apt-get autoclean -y

# Create non-root user and group
RUN groupadd -r appuser --gid=1001 && \
    useradd -r -g appuser --uid=1001 --home-dir=/app --shell=/bin/false appuser

# Copy collector binary and shared libs
COPY --from=builder --chown=appuser:appuser /src/bin/collector /app/
COPY --from=builder --chown=appuser:appuser /src/hack/deploys/collector/start.sh /app/
COPY --from=builder --chown=appuser:appuser /src/hack/configs/collector/config.yaml /app/

RUN chmod +x /app/start.sh /app/collector && \
    chown -R appuser:appuser /app

WORKDIR /app

USER appuser

# Default OTLP ports (gRPC + HTTP)
EXPOSE 4317 4318 8889

CMD ["/app/start.sh"]
