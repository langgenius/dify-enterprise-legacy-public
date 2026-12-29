#!/bin/bash
set -e

LINTER_PKG="./checker"
TARGET_PATHS="../pkg/..."

echo "Finding checkers and building arguments..."

ARGS_ARRAY=()

for config_file in checker/*/config.yaml; do
    [ -e "$config_file" ] || continue
    checker_name=$(basename "$(dirname "$config_file")")
    echo "  - Found checker: '$checker_name' with config: '$config_file'"

    ARGS_ARRAY+=("-${checker_name}.config=${config_file}")
done

if [ ${#ARGS_ARRAY[@]} -eq 0 ]; then
    echo "⚠️ No checkers with config files found. Running linter with default settings."
fi

echo ""
echo "🚀 Running All Checkers..."

go run "${LINTER_PKG}" "${ARGS_ARRAY[@]}" "${TARGET_PATHS}"

echo ""
echo "✅ All checks passed successfully!"