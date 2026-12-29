from __future__ import annotations

import json
from pathlib import Path

from wire_frames import golden_frames

GOLDEN_PATH = (
    Path(__file__).resolve().parents[4]
    / "pkg/apprunner/worker/testdata/wire_frames.json"
)


def test_golden_frames_match_the_builders() -> None:
    assert GOLDEN_PATH.exists(), f"missing golden file: {GOLDEN_PATH}"
    recorded = json.loads(GOLDEN_PATH.read_text())
    assert recorded == golden_frames(), (
        "wire frames changed; run `make regen-wire-frames` and check the Go "
        "decoders still accept the result"
    )


def test_every_task_event_carries_what_go_requires() -> None:
    for name in ("task_event",):
        data = golden_frames()[name]["data"]
        assert data["kind"], name
        assert "public_payload" in data, name
