# Build the manager binary
FROM golang:1.26 AS builder

COPY . /src
WORKDIR /src

RUN GOTOOLCHAIN=auto make binary WHAT=plugin-crd

# Use distroless as minimal base image to package the manager binary
# Refer to https://github.com/GoogleContainerTools/distroless for more details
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

WORKDIR /app

# Copy files with proper ownership
COPY --from=builder --chown=appuser:appuser /src/bin /app

# Ensure executable has correct permissions
RUN chmod +x /app/plugin-crd && \
    chown -R appuser:appuser /app

# Switch to non-root user
USER appuser

CMD ["./plugin-crd"]
