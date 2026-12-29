FROM golang:1.26 AS builder

COPY . /src
WORKDIR /src

RUN GOTOOLCHAIN=auto GOPRIVATE="github.com/langgenius" make binary WHAT=enterprise
RUN GOTOOLCHAIN=auto GOPRIVATE="github.com/langgenius" make binary WHAT=clusterid
RUN mkdir -p /src/hack/deploys/enterprise/libs

FROM ubuntu:24.04

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates  \
    netbase \
    && rm -rf /var/lib/apt/lists/ \
    && apt-get autoremove -y && apt-get autoclean -y

# Create non-root user and group
RUN groupadd -r appuser --gid=1001 && \
    useradd -r -g appuser --uid=1001 --home-dir=/app --shell=/bin/false appuser

# Copy files with proper ownership
COPY --from=builder --chown=appuser:appuser /src/bin/enterprise /src/bin/clusterid /app/
COPY --from=builder --chown=appuser:appuser /src/hack/configs/enterprise/config.yaml /app/

# Copy libraries (need to be readable by all users)
COPY --from=builder /src/hack/deploys/enterprise/libs/. /usr/lib/

# Ensure executables have correct permissions
RUN chmod +x /app/enterprise /app/clusterid && \
    chown -R appuser:appuser /app

WORKDIR /app

# Switch to non-root user
USER appuser

EXPOSE 8082

CMD ["/app/enterprise", "-conf", "/app/config.yaml"]
