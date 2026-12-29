#!/bin/bash
ARCH=$(uname -m)

# Create a writable copy of the config if architecture adjustment is needed
if [[ "$ARCH" == "arm"* ]] || [[ "$ARCH" == "aarch"* ]]; then
    # Copy config to temp location since we can't modify in place as non-root
    cp /app/config.yaml /tmp/config.yaml
    sed 's/amd64/arm64/g' /tmp/config.yaml > /tmp/config-modified.yaml
    /app/audit -conf /tmp/config-modified.yaml
else
    /app/audit -conf /app/config.yaml
fi
