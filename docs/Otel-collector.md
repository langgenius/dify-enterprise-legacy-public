# Developping otel components

You need to install `ocb` and put in working directory.
```sh
curl --proto '=https' --tlsv1.2 -fL -o ocb https://github.com/open-telemetry/opentelemetry-collector-releases/releases/download/cmd%2Fbuilder%2Fv0.140.0/ocb_0.140.0_darwin_arm64 && chmod +x ocb

```

## Workflow
1. Create component in `pkg/otel/`. The component can be one of
    - exporter
    - processor
    - extension(/middleware)
    - ...

2. Refer to the component in `hack/collector/build-config.yaml`
To refer to a local component, we need to set module to our current repo, and specify its import path, for example
```yaml
- gomod: github.com/langgenius/dify-enterprise v0.0.1
  path: .
  import: github.com/langgenius/dify-enterprise/pkg/otel/extensions/example

```

3. Generate the code
```sh
make generate-collector
```
And the source code will be available in `cmd/collector`


# Config loading
## Config source
The collector binary reads the enterprise database connection from the environment
in one place only — `common.DataSourceFromEnv` in `pkg/apis/common/env.go`. Both of
its DB consumers share that helper:

- the **dbprovider** confmap provider (`pkg/otel/confmap/provider/dbprovider`), which
  loads the collector's dynamic configuration from `sysconfig` at startup; and
- the **tokenquota** exporter (`pkg/otel/exporters/tokenquota`), which persists
  resource-group token usage.

The `db:` scheme is purely a routing token — no connection parameters are embedded in
it. This keeps credentials off any URL path, so passwords containing URL-reserved
characters (`#`, `@`, `?`, `/`, `:`, `%`) are safe. Engine selection is driven by
`DB_ENGINE` and dispatched through `common.ConfigFromDbInstance`, the same helper the
main enterprise service uses.

```
./collector --config db: --config /app/config.yaml
```

Required environment variables:
- `DB_ENGINE` — one of `postgres`, `mysql`, `tidb`
- `DB_HOST`, `DB_PORT`
- `ENTERPRISE_DB_USER`, `ENTERPRISE_DB_PASS`, `ENTERPRISE_DB_NAME`

Optional (per engine):
- Postgres: `DB_SSL_MODE` (default `disable`), `DB_EXTRAS`
- MySQL / TiDB: `DB_TLS`, `DB_PARAMS`
