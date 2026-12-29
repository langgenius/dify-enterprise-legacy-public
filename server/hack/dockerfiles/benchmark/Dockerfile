FROM grafana/xk6:1.3.2 AS builder

WORKDIR /builder

# Build k6 with the SSE extension.
# Pin K6_VERSION: an unpinned build resolves go.k6.io/k6@latest, and k6 >= v1.8.2
# requires go 1.26, which the Go 1.25 toolchain in grafana/xk6:1.3.2 cannot satisfy.
# xk6-sse v0.1.12 also depends on go.k6.io/k6 v1, so k6 v2 is not an option yet.
# Pass it via --k6-version, not as a positional argument: ARG becomes an env var
# inside RUN, and xk6 binds K6_VERSION to that flag.
ARG K6_VERSION=v1.8.1
ARG XK6_SSE_VERSION=v0.1.12
RUN xk6 build --k6-version ${K6_VERSION} --with github.com/phymbert/xk6-sse@${XK6_SSE_VERSION} --output /builder/k6


FROM python:3.12-slim AS runtime

ARG TARGETARCH
ARG KUBECTL_VERSION=v1.37.1

# kubectl reads pod restarts when platform is configured; jinja2 renders report.md.
RUN pip3 install --no-cache-dir jinja2==3.1.6
ADD --chmod=755 https://dl.k8s.io/release/${KUBECTL_VERSION}/bin/linux/${TARGETARCH}/kubectl /usr/local/bin/kubectl
COPY --from=builder /builder/k6 /usr/local/bin/k6

WORKDIR /app/benchmark
COPY test/benchmark/capacity ./
COPY --chmod=755 hack/deploys/benchmark/start.sh /app/start.sh

ENTRYPOINT ["/app/start.sh"]
