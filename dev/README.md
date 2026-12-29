# Development Setup

## Example layout

```text
dify-aio/
├── deploy-files/
├── dify/
│   ├── api/
│   └── web/
└── dify-enterprise/
    ├── dev/
    ├── server/
    └── web/
```

## 1. Set up Dify core

Follow the setup in [dify/api/README.md](https://github.com/langgenius/dify/blob/main/api/README.md).

This dev setup assumes:

- Dify web is available at `http://localhost:3000`
- Dify core backend is available at `http://localhost:5001`
- middleware services like PostgreSQL, Redis, and plugin daemon are exposed on the host
- `deploy-files` is checked out as a sibling directory of this repo

## 2. Configure Enterprise dev env

From `dify-enterprise/dev`, copy the example env file and update the shared values to match your Dify core and middleware setup:

```bash
cp .env.example .env
```

Key values to check:

- `INNER_API_KEY`, which must match `INNER_API_KEY` that you add to `dify/api/.env`
- `SECRET_KEY` from Dify core
- Enterprise local-only settings:
  - License verification uses WASM by default; `ENTERPRISE_VERIFY_LIB_SOURCE` must point to `libdify_verify.wasm`
  - if the file is missing or invalid, Enterprise may log a wasm instantiation error for `/usr/lib/libdify_verify.wasm`
  - `DIFY_ENTERPRISE_FAKE_NID` is enabled by default in `.env.example` for local Docker/Desktop development because some local container environments do not expose `/sys/class/dmi/id/product_uuid`
  - unset `DIFY_ENTERPRISE_FAKE_NID` if you need the real machine/cluster id instead of the local fake id

## 3. Start Dify Enterprise services

```bash
docker compose --env-file .env -f docker-compose.yaml up -d --build
```

This starts:

- `dify-enterprise`
- `dify-audit`
- `dify-plugin-manager`
- `gateway`

The gateway is exposed on `http://localhost:8082` by default.

## 4. Start Dify Enterprise frontend

Build and start the Enterprise frontend on `:3001`:

```bash
cd ../web
pnpm install
pnpm build
PORT=3001 pnpm start
```

## Expected local URLs

- Dify web: `http://localhost:3000`
- Dify core backend: `http://localhost:5001`
- Dify Enterprise frontend dev server: `http://localhost:3001`
- Dify Enterprise gateway: `http://localhost:8082`

Use `http://localhost:8082` in the browser so the Enterprise frontend and Enterprise API share the same origin.

## 5. Initialize license and log in

After the services are up, initialize the license at [license.dify.dev](https://license.dify.dev/).

Then log in to the Enterprise dashboard at `http://localhost:8082` with:

- account: `dashboard@dify.ai`

## Dify core inner API requirement

Enterprise calls Dify core's `/inner_api/enterprise/*` endpoints with the
`X-Inner-Api-Key` header. In Dify core this is controlled by `INNER_API` and
`INNER_API_KEY` in code, but those settings are not listed in
`dify/api/.env.example`.

Add these to `dify/api/.env` when using Enterprise:

```bash
INNER_API=true
INNER_API_KEY=<same value as INNER_API_KEY in dev/.env>
```
