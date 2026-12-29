#!/usr/bin/env bash
# Reference build script for Dify Enterprise external plugin builds
# (builderName: none). Builds and pushes a plugin image whose name matches
# what the plugin-connector expects. Self-contained: the Dockerfile
# templates and container entrypoint are embedded below. Reference
# implementation — adapt freely.
set -euo pipefail

BOLD=""; RED=""; GREEN=""; YELLOW=""; CYAN=""; RESET=""
if [ -t 1 ]; then
    BOLD=$'\033[1m'; RED=$'\033[31m'; GREEN=$'\033[32m'; YELLOW=$'\033[33m'; CYAN=$'\033[36m'; RESET=$'\033[0m'
fi

info()  { echo "${CYAN}$*${RESET}"; }
ok()    { echo "${GREEN}✔ $*${RESET}"; }
warn()  { echo "${YELLOW}⚠ $*${RESET}"; }
die()   { echo "${RED}✘ $*${RESET}" >&2; exit 1; }

# Escapes a value for safe use on the replacement side of a sed 's|...|VALUE|' expression.
sed_escape() { printf '%s' "$1" | sed -e 's/[\\&|]/\\&/g'; }

need_val() { [ $# -ge 2 ] || { warn "missing value for $1"; usage 1; }; }

# --- Embedded build assets ---------------------------------------------------
# Dockerfile templates and container entrypoint, pinned byte-for-byte against
# the in-tree generator by server/pkg/generator/docs_pin_test.go.

emit_entrypoint() {
    cat <<'EMBED_ENTRYPOINT'
#!/bin/bash
export INSTALL_METHOD=serverless
export SERVERLESS_PORT=8080
export SERVERLESS_HOST=0.0.0.0
exec python -m main
EMBED_ENTRYPOINT
}

emit_dockerfile_pip() {
    cat <<'EMBED_DOCKERFILE_PIP'
FROM {{BASE_IMAGE}}

WORKDIR /app
ADD . /app


RUN apt update && apt install -y --no-install-recommends \
    ffmpeg \
    build-essential \
    && rm -rf /var/lib/apt/lists/*




RUN pip install -r requirements.txt



RUN chmod -R 755 /app/*.sh



ENTRYPOINT ["/app/entrypoint.sh"]
EMBED_DOCKERFILE_PIP
}

emit_dockerfile_uv() {
    cat <<'EMBED_DOCKERFILE_UV'
FROM {{BASE_IMAGE}}

WORKDIR /app
ADD . /app


RUN apt update && apt install -y --no-install-recommends \
    ffmpeg \
    build-essential \
    && rm -rf /var/lib/apt/lists/*




ENV UV_LINK_MODE=copy
ENV UV_COMPILE_BYTECODE=1
RUN uv sync --no-dev
ENV PATH="/app/.venv/bin:$PATH"


RUN chmod -R 755 /app/*.sh



ENTRYPOINT ["/app/entrypoint.sh"]
EMBED_DOCKERFILE_UV
}
# -----------------------------------------------------------------------------

usage() {
    cat <<EOF
${BOLD}Usage:${RESET} $0 --pkg <plugin.difypkg> --prefix <registry-prefix> --base-image <image> [options]

Builds and pushes a Dify Enterprise plugin image for external-build mode.

${BOLD}Required:${RESET}
  --pkg <path>         Path to the plugin .difypkg file
  --prefix <prefix>    Registry prefix, e.g. registry.example.com/dify-plugins
                       (must equal the connector's builder.none.imagePrefix)
  --base-image <img>   Plugin base image for this EE release — see README.md

${BOLD}Options:${RESET}
  --image <ref>        Skip derivation; use this exact image ref
                       (the status message is "waiting for image <ref>" —
                        extract just the ref:
                        kubectl get dp -n <ns> <name> -o jsonpath='{.status.message}' | awk '{print \$NF}')
  --pip-mirror <url>   PyPI mirror for the build
  --skip-apt           Drop the apt system-package step (ffmpeg, build-essential)
                       from the Dockerfile — use when the base image already
                       ships them (the official langgenius base images do) or
                       the build machine has no apt network access.
                       Also restores the base image's non-root runtime user
                       after the build steps (see --runtime-user)
  --runtime-user <u>   Runtime user restored under --skip-apt (default: appuser,
                       the user in the official base images). Build steps always
                       run as root; only the final runtime user is set here
  --platform <p>       Target platform (default: linux/amd64 — must match your
                       cluster nodes; a mismatch pulls fine then crashes with
                       'exec format error')
  --dry-run            Print the Dockerfile and image ref, build nothing
  --no-push            Stop after the build: the image is left in the local
                       docker daemon under its exact ref, for your own push
                       pipeline (docker push <ref>, or retag for staging —
                       the FINAL name in the registry must stay the exact ref)
  --save <path.tar>    Also export the built image with 'docker save' to this
                       tarball (for scan/transfer pipelines; implies --no-push)
  -h, --help           This help

${BOLD}Example:${RESET}
  $0 --pkg langgenius-aws_0.0.1.difypkg \\
     --prefix registry.example.com/dify-plugins \\
     --base-image registry.example.com/dify/dify-ee-plugin-build-base-python-3.12:<release-tag>
EOF
    exit "${1:-0}"
}

PKG="" PREFIX="" BASE_IMAGE="" IMAGE_OVERRIDE="" PIP_MIRROR="" DRY_RUN="" NO_PUSH="" SAVE_PATH="" SKIP_APT="" PLATFORM="linux/amd64" RUNTIME_USER="appuser"
while [ $# -gt 0 ]; do
    case "$1" in
        --pkg)        need_val "$@"; PKG="$2"; shift 2 ;;
        --prefix)     need_val "$@"; PREFIX="${2%/}"; shift 2 ;;
        --base-image) need_val "$@"; BASE_IMAGE="$2"; shift 2 ;;
        --image)      need_val "$@"; IMAGE_OVERRIDE="$2"; shift 2 ;;
        --pip-mirror) need_val "$@"; PIP_MIRROR="$2"; shift 2 ;;
        --platform)   need_val "$@"; PLATFORM="$2"; shift 2 ;;
        --no-push)    NO_PUSH=1; shift ;;
        --skip-apt)   SKIP_APT=1; shift ;;
        --runtime-user) need_val "$@"; RUNTIME_USER="$2"; shift 2 ;;
        --save)       need_val "$@"; SAVE_PATH="$2"; NO_PUSH=1; shift 2 ;;
        --dry-run)    DRY_RUN=1; shift ;;
        -h|--help)    usage 0 ;;
        *)            warn "unknown argument: $1"; usage 1 ;;
    esac
done

DIFY_CLI="${DIFY_PLUGIN_CLI:-dify}"

echo "${BOLD}[1/5] Preflight checks${RESET}"
[ -n "$PKG" ] || { warn "--pkg is required"; usage 1; }
[ -f "$PKG" ] || die "plugin package not found: $PKG"
[ -n "$BASE_IMAGE" ] || { warn "--base-image is required (see README.md for your release's base image)"; usage 1; }
command -v docker >/dev/null || die "docker not found in PATH"
command -v unzip  >/dev/null || die "unzip not found in PATH"
if [ -z "$IMAGE_OVERRIDE" ]; then
    [ -n "$PREFIX" ] || { warn "--prefix is required (or pass --image)"; usage 1; }
    command -v "$DIFY_CLI" >/dev/null || die "dify plugin CLI not found (looked for '$DIFY_CLI').
  Install it following https://github.com/langgenius/dify-plugin-daemon#cli
  or set DIFY_PLUGIN_CLI to its path. It computes the plugin checksum —
  the checksum algorithm is NOT reproducible with standard shell tools."
fi
ok "preflight passed"

echo "${BOLD}[2/5] Parsing plugin package${RESET}"
MANIFEST=$(unzip -p "$PKG" manifest.yaml 2>&1) \
    || die "could not read manifest.yaml inside $PKG — is it a valid .difypkg (zip) file?
$MANIFEST"
# strip surrounding quotes and CR so quoted scalars / CRLF manifests derive the same ref as the platform's YAML parser
NAME=$(printf '%s\n' "$MANIFEST" | awk '/^name:/{gsub(/[\r"\047]/,"",$2); print $2; exit}')
VERSION=$(printf '%s\n' "$MANIFEST" | awk '/^version:/{gsub(/[\r"\047]/,"",$2); print $2; exit}')
[ -n "$NAME" ] && [ -n "$VERSION" ] || die "could not read name/version from manifest.yaml inside $PKG"
ok "plugin: ${BOLD}${NAME}${RESET}${GREEN} version: ${BOLD}${VERSION}${RESET}"

echo "${BOLD}[3/5] Deriving image reference${RESET}"
if [ -n "$IMAGE_OVERRIDE" ]; then
    IMAGE="$IMAGE_OVERRIDE"
    info "using provided image ref (derivation skipped)"
else
    CLI_OUT=$("$DIFY_CLI" plugin checksum "$PKG" 2>&1) \
        || die "'$DIFY_CLI plugin checksum $PKG' failed:
$CLI_OUT"
    # checksum is a sha256 hex string; match it directly instead of coupling to the CLI's log format
    CHECKSUM=$(printf '%s\n' "$CLI_OUT" | grep -oE '[a-f0-9]{64}' | tail -1) || true
    [ -n "$CHECKSUM" ] || die "no checksum found in '$DIFY_CLI plugin checksum $PKG' output:
$CLI_OUT"
    if command -v md5sum >/dev/null; then
        ID=$(printf '%s' "$CHECKSUM" | md5sum | cut -d' ' -f1)
    else
        ID=$(printf '%s' "$CHECKSUM" | md5 -q)   # macOS
    fi
    IMAGE="${PREFIX}/${NAME}-${ID}:${VERSION}"
    info "checksum: $CHECKSUM"
fi
echo ""
echo "  ${BOLD}IMAGE: ${IMAGE}${RESET}"
echo ""
warn "this ref must match the connector's expectation exactly — the tag is immutable, never re-push it with different content"

echo "${BOLD}[4/5] Building image${RESET}"
WORKDIR=$(mktemp -d)
trap 'rm -rf "$WORKDIR"' EXIT
unzip -q "$PKG" -d "$WORKDIR"
emit_entrypoint > "$WORKDIR/entrypoint.sh"
chmod 755 "$WORKDIR/entrypoint.sh"

if [ -f "$WORKDIR/pyproject.toml" ]; then
    emit_dockerfile_uv > "$WORKDIR/Dockerfile.template"
    info "pyproject.toml found — using uv variant"
else
    emit_dockerfile_pip > "$WORKDIR/Dockerfile.template"
    info "requirements.txt flow — using pip variant"
fi
sed "s|{{BASE_IMAGE}}|${BASE_IMAGE}|g" "$WORKDIR/Dockerfile.template" > "$WORKDIR/Dockerfile"
rm -f "$WORKDIR/Dockerfile.template"
# newline in a sed replacement must be a backslash-escaped literal newline:
# portable across GNU and BSD sed (BSD treats \n in replacements as 'n')
NL=$'\n'
# In-cluster builds run under kaniko, which executes RUN as root and ignores the
# base image's USER. docker and podman honour it, so the same Dockerfile fails on
# 'RUN chmod' against root-owned files. Raise privileges for the build steps.
sed -i.bak "s|^WORKDIR /app$|USER root\\${NL}WORKDIR /app|" "$WORKDIR/Dockerfile"
rm -f "$WORKDIR/Dockerfile.bak"
if [ -n "$SKIP_APT" ]; then
    sed -i.bak '/^RUN apt update/,/rm -rf \/var\/lib\/apt\/lists/d' "$WORKDIR/Dockerfile"
    rm -f "$WORKDIR/Dockerfile.bak"
    info "apt step removed (--skip-apt)"
    sed -i.bak "s|^ENTRYPOINT |USER ${RUNTIME_USER}\\${NL}ENTRYPOINT |" "$WORKDIR/Dockerfile"
    rm -f "$WORKDIR/Dockerfile.bak"
    info "runtime user restored to ${RUNTIME_USER}"
fi
if [ -n "$PIP_MIRROR" ]; then
    printf '%s' "$PIP_MIRROR" | grep -qE '^[a-z]+://' \
        || die "--pip-mirror must be a full URL including scheme (e.g. https://pypi.example.com/simple), got: $PIP_MIRROR"
    MIRROR_HOST=$(printf '%s' "$PIP_MIRROR" | sed -E 's|^[a-z]+://([^/]+).*|\1|')
    PIP_MIRROR_ESC=$(sed_escape "$PIP_MIRROR")
    MIRROR_HOST_ESC=$(sed_escape "$MIRROR_HOST")
    if [ -f "$WORKDIR/pyproject.toml" ]; then
        sed -i.bak "s|^RUN uv sync|ENV UV_DEFAULT_INDEX=${PIP_MIRROR_ESC}\\${NL}RUN uv sync|" "$WORKDIR/Dockerfile"
    else
        sed -i.bak "s|^RUN pip install -r requirements.txt$|RUN pip install -r requirements.txt -i ${PIP_MIRROR_ESC} --trusted-host ${MIRROR_HOST_ESC}|" "$WORKDIR/Dockerfile"
    fi
    rm -f "$WORKDIR/Dockerfile.bak"
    info "pip mirror applied: $PIP_MIRROR"
fi

if [ -n "$DRY_RUN" ]; then
    echo "${BOLD}--- Dockerfile (dry run) ---${RESET}"
    cat "$WORKDIR/Dockerfile"
    ACTION="build and push"
    [ -n "$NO_PUSH" ] && ACTION="build (push skipped: --no-push)"
    [ -n "$SAVE_PATH" ] && ACTION="build and save to ${SAVE_PATH} (push skipped)"
    ok "dry run complete. Would ${ACTION}: $IMAGE (platform: $PLATFORM)"
    exit 0
fi

info "target platform: $PLATFORM (override with --platform if your cluster nodes differ)"
docker build --platform "$PLATFORM" -t "$IMAGE" "$WORKDIR" || die "docker build failed.
  Common causes:
  - base image not pullable: verify --base-image against README.md's map for your EE release
  - base image lacks $PLATFORM variant: adjust --platform
  - dependency install failure: check requirements.txt / pyproject.toml, consider --pip-mirror"
ok "build complete"

if [ -n "$SAVE_PATH" ]; then
    docker save -o "$SAVE_PATH" "$IMAGE" || die "docker save failed"
    ok "saved: $SAVE_PATH"
fi

if [ -n "$NO_PUSH" ]; then
    echo "${BOLD}[5/5] Push skipped (--no-push)${RESET}"
    echo ""
    echo "  Image is in the local docker daemon. Hand it to your push pipeline;"
    echo "  it must land in the registry under this exact name:"
    echo ""
    echo "  ${BOLD}${IMAGE}${RESET}"
    echo ""
    echo "  Direct push:  docker push ${IMAGE}"
    [ -n "$SAVE_PATH" ] && echo "  From tarball: docker load -i ${SAVE_PATH} && docker push ${IMAGE}"
    exit 0
fi

echo "${BOLD}[5/5] Pushing image${RESET}"
docker push "$IMAGE" || die "docker push failed.
  Common causes:
  - not logged in: docker login ${IMAGE%%/*}
  - credentials lack push permission for this repository path
  - repository does not exist and the registry does not auto-create it"
ok "pushed: $IMAGE"

echo ""
ok "${BOLD}Done.${RESET}${GREEN} If an install is waiting on this image (status WaitingImage), it resumes automatically within ~5 minutes. Installing the plugin in Dify after this push starts instantly."
