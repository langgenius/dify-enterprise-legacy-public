# syntax=docker/dockerfile:1.7

ARG GO_VERSION=1.26.10
ARG PYTHON_VERSION=3.12
ARG UV_IMAGE=ghcr.io/astral-sh/uv:0.11.15

FROM ${UV_IMAGE} AS uv-bin

FROM golang:${GO_VERSION} AS app-runner-builder
ARG APP_RUNNER_VERSION
WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    GOTOOLCHAIN=local GOPRIVATE="github.com/langgenius" go mod download

COPY cmd ./cmd
COPY pkg ./pkg
RUN test -n "${APP_RUNNER_VERSION}"
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    GOTOOLCHAIN=local GOPRIVATE="github.com/langgenius" \
    go build -trimpath -ldflags="-s -w -X main.Version=${APP_RUNNER_VERSION}" -o /out/app-runner ./cmd/app-runner

COPY hack/runtime/app-runner/*.py ./hack/runtime/app-runner/
COPY hack/runtime/app-runner/dify_run_protocol ./hack/runtime/app-runner/dify_run_protocol
COPY hack/configs/app-runner/config.yaml ./hack/configs/app-runner/config.yaml

FROM golang:${GO_VERSION} AS slim-builder

ARG SLIM_REF=main
ARG TARGETARCH

RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates git && \
    rm -rf /var/lib/apt/lists/* && \
    mkdir -p /out && \
    git clone -q --depth=1 --branch=${SLIM_REF} \
      https://github.com/langgenius/dify-plugin-daemon.git /src/dify-plugin-daemon && \
    cd /src/dify-plugin-daemon && \
    CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH} GOTOOLCHAIN=local \
      go build -trimpath -ldflags="-s -w" -o /out/slim ./cmd/slim && \
    chmod +x /out/slim

FROM python:${PYTHON_VERSION}-slim AS graphon-builder
ARG GRAPHON_REF=cb0194f35b627f8d1c1e32263ca54dcd1b3c908c

COPY --from=uv-bin /uv /uvx /usr/local/bin/

RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates git && \
    rm -rf /var/lib/apt/lists/* && \
    mkdir -p /app/hack/runtime/app-runner/graphon && \
    python -m venv --without-pip /app/hack/runtime/app-runner/graphon/.venv && \
    uv pip install \
      --python /app/hack/runtime/app-runner/graphon/.venv/bin/python \
      --no-cache \
      "git+https://github.com/langgenius/graphon.git@${GRAPHON_REF}" \
      "filelock==4.2.1" && \
    find /app/hack/runtime/app-runner/graphon/.venv -type d \
      \( -name "__pycache__" -o -name "tests" -o -name "test" \) \
      -prune -exec rm -rf {} + && \
    find /app/hack/runtime/app-runner/graphon/.venv -type f \
      \( -name "*.pyc" -o -name "*.pyo" \) \
      -delete

FROM python:${PYTHON_VERSION}-slim

# tini reaps the fork-server's workers when they are orphaned onto PID 1;
# the Go process never waits on children it did not spawn.
RUN apt-get update && \
    apt-get install -y --no-install-recommends tini && \
    rm -rf /var/lib/apt/lists/*

RUN groupadd -r appuser --gid=1001 && \
    useradd -r -g appuser --uid=1001 --home-dir=/app --shell=/bin/false appuser

COPY --from=app-runner-builder --chown=appuser:appuser /out/app-runner /app/
COPY --from=app-runner-builder --chown=appuser:appuser /src/hack/runtime/app-runner/*.py /app/hack/runtime/app-runner/
COPY --from=app-runner-builder --chown=appuser:appuser /src/hack/runtime/app-runner/dify_run_protocol /app/hack/runtime/app-runner/dify_run_protocol
COPY --from=app-runner-builder --chown=appuser:appuser /src/hack/configs/app-runner/config.yaml /app/hack/configs/app-runner/config.yaml
COPY --from=slim-builder --chown=appuser:appuser /out/slim /app/hack/runtime/app-runner/slim
COPY --from=graphon-builder --chown=appuser:appuser /app/hack/runtime/app-runner/graphon /app/hack/runtime/app-runner/graphon
# The slim plugin executor shells out to uv to build each plugin's Python env,
# so uv must be present at runtime, not just in the graphon build stage.
COPY --from=uv-bin /uv /uvx /usr/local/bin/

ENV APPRUNNER_GRAPHON_DIR=/app/hack/runtime/app-runner/graphon \
    APPRUNNER_SLIM_BINARY=/app/hack/runtime/app-runner/slim \
    APPRUNNER_SLIM_PLUGIN_FOLDER=/app/hack/runtime/app-runner/.slim/plugins \
    PYTHONDONTWRITEBYTECODE=1 \
    PATH="/app/hack/runtime/app-runner/graphon/.venv/bin:${PATH}"

RUN install -d -o appuser -g appuser /app/hack/runtime/app-runner/.slim/plugins && \
    chmod +x /app/app-runner /app/hack/runtime/app-runner/graphon_runner_server.py /app/hack/runtime/app-runner/slim

WORKDIR /app

USER appuser

EXPOSE 8080 8081

ENTRYPOINT ["/usr/bin/tini", "--"]

CMD ["/app/app-runner", "server", "start", "-conf", "/app/hack/configs/app-runner/config.yaml"]
