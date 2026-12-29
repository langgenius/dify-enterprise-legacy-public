FROM golang:1.26 AS builder

COPY . /src
WORKDIR /src

RUN GOPRIVATE="github.com/langgenius" make build

FROM debian:stable-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates  \
    netbase \
    && rm -rf /var/lib/apt/lists/ \
    && apt-get autoremove -y && apt-get autoclean -y

RUN mkdir -p /app/conf/

COPY --from=builder /src/bin/clusterid /src/bin/server /app/
COPY --from=builder /src/artifacts/libs /usr/lib
COPY --from=builder /src/conf/config.example.yaml /app/conf/config.yaml

WORKDIR /app

EXPOSE 8082

CMD ["/app/server"]
