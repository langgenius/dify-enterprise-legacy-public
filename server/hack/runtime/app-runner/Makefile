# Self-contained tooling for the app-runner worker. Deliberately not wired into
# the repository root Makefile or CI: this is a thin runtime, so its checks stay
# local and opt-in.
#
#   make venv    create .venv from pyproject
#   make fmt     format and apply safe lint fixes
#   make check   graphon ref guard + format check + lint + type check
#   make test    pytest
#
# To work against a local graphon checkout:
#
#   uv sync && uv pip install -e ../../../../../graphon

DOCKERFILE := ../../dockerfiles/app-runner/Dockerfile

.PHONY: venv fmt check check-graphon-ref test regen-wire-frames

venv:
	uv sync

fmt:
	uv run ruff format .
	uv run ruff check --fix .

check: check-graphon-ref
	uv run ruff format --check .
	uv run ruff check .
	uv run ty check .

# The image decides which graphon the worker runs; a dev environment
# resolving a different one would check against code that never ships.
check-graphon-ref:
	@image_ref=$$(sed -n 's/^ARG GRAPHON_REF=//p' $(DOCKERFILE)); \
	grep -qE "(rev|branch) = \"$$image_ref\"" pyproject.toml \
	  || { echo "graphon ref differs from $(DOCKERFILE) ($$image_ref)"; exit 1; }

test:
	uv run pytest

# Rewrite the golden wire frames the Go decoders are tested against.
regen-wire-frames:
	uv run python -c "import json,pathlib,sys; sys.path.insert(0,'.'); \
	from wire_frames import golden_frames; \
	pathlib.Path('../../../pkg/apprunner/worker/testdata/wire_frames.json') \
	  .write_text(json.dumps(golden_frames(), indent=2, sort_keys=True) + '\n')"
