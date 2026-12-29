FROM golang:1.26 AS builder

COPY . /src
WORKDIR /src

RUN GOTOOLCHAIN=auto make binary WHAT=plugin-connector

FROM ubuntu:24.04

RUN apt-get update && \
    apt-get install -y --no-install-recommends \
    ca-certificates  \
    netbase \
    && rm -rf /var/lib/apt/lists/ \
    && apt-get autoremove -y && apt-get autoclean -y

# Create non-root user and group
RUN groupadd -r appuser --gid=1001 && \
    useradd -r -g appuser --uid=1001 --home-dir=/app --shell=/bin/false appuser

# Create data directory with proper ownership
RUN mkdir -p /data/conf && chown -R appuser:appuser /data

# Copy files with proper ownership
COPY --from=builder --chown=appuser:appuser /src/bin /app

# Ensure executable has correct permissions
RUN chmod +x /app/plugin-connector && \
    chown -R appuser:appuser /app

WORKDIR /app

# Switch to non-root user
USER appuser

EXPOSE 8000

VOLUME /data/conf

CMD ["./plugin-connector"]
