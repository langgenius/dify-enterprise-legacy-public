#!/usr/bin/env bash
# Sourced by make-rules/*.sh. Resolves monorepo root and server/ (ENTERPRISE_ROOT).
# Layout: <repo>/make-rules/env.sh → PROJECT_ROOT=<repo>, ENTERPRISE_ROOT=<repo>/server
if [[ -z "${BASH_SOURCE[0]:-}" ]]; then
	echo "env.sh must be sourced from another script" >&2
	return 1 2>/dev/null || exit 1
fi
_make_rules_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
PROJECT_ROOT="$(cd "${_make_rules_dir}/.." && pwd -P)"
ENTERPRISE_ROOT="${PROJECT_ROOT}/server"
export PROJECT_ROOT ENTERPRISE_ROOT
