#!/bin/bash

set -e

# Collector (and its internal tokenquota exporter) read the enterprise DB
# connection from the environment via common.DataSourceFromEnv. No DSN is
# assembled here, so credentials with URL-reserved characters (#, @, ?, /,
# :, %) are safe.
#
# Required:
#   DB_ENGINE              — postgres | mysql | tidb
#   DB_HOST, DB_PORT
#   ENTERPRISE_DB_USER, ENTERPRISE_DB_PASS, ENTERPRISE_DB_NAME
# Optional:
#   DB_SSL_MODE            — postgres only (default "disable")
#   DB_EXTRAS              — postgres only
#   DB_TLS                 — mysql/tidb only
#   DB_PARAMS              — mysql/tidb only

./collector --config db: --config /app/config.yaml
