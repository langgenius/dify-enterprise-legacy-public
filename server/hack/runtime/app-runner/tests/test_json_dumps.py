from __future__ import annotations

import pytest
from graphon.file import File, FileTransferMethod, FileType

from protocol import json_dumps, json_loads
from telemetry_transport import DEPTH_EXCEEDED, MAX_WALK_DEPTH, json_safe


def test_frame_preserves_utf8_and_nested_keys() -> None:
    frame = {"key": [{"名字": "值"}, {"name": "value"}]}
    encoded = json_dumps(frame)
    assert encoded == '{"key":[{"名字":"值"},{"name":"value"}]}'.encode()
    assert json_loads(encoded) == frame


@pytest.mark.parametrize("token", [b"NaN", b"Infinity", b"-Infinity", b"1e400"])
def test_frame_rejects_nonfinite_numbers(token: bytes) -> None:
    with pytest.raises(ValueError):
        json_loads(b'{"value":' + token + b"}")


def test_json_dumps_rejects_unknown_type() -> None:
    class _Custom:
        def __str__(self) -> str:
            return "custom-repr"

    with pytest.raises(TypeError):
        json_dumps({"key": _Custom()})


def test_json_dumps_rejects_bytes() -> None:
    with pytest.raises(TypeError):
        json_dumps({"b": b"hello"})


def test_json_safe_hides_internal_file_reference() -> None:
    file = File(
        file_id="11111111-1111-4111-8111-111111111111",
        file_type=FileType.IMAGE,
        transfer_method=FileTransferMethod.REMOTE_URL,
        remote_url="https://external.example/cat.png",
        reference="http://internal.example/cat.png",
        filename="cat.png",
        extension=".png",
        mime_type="image/png",
        size=12,
    )

    serialized = json_safe(file)

    assert serialized["id"] == "11111111-1111-4111-8111-111111111111"
    assert serialized["related_id"] == "11111111-1111-4111-8111-111111111111"
    assert serialized["upload_file_id"] == "11111111-1111-4111-8111-111111111111"
    assert serialized["url"] == "https://external.example/cat.png"
    assert serialized["remote_url"] == "https://external.example/cat.png"
    assert "reference" not in serialized


def test_json_safe_hides_file_urls_from_telemetry() -> None:
    file = File(
        file_id="11111111-1111-4111-8111-111111111111",
        file_type=FileType.IMAGE,
        transfer_method=FileTransferMethod.REMOTE_URL,
        remote_url="https://external.example/cat.png",
        reference="http://internal.example/cat.png",
    )

    serialized = json_safe(file, include_file_urls=False)

    assert serialized["id"] == "11111111-1111-4111-8111-111111111111"
    assert "reference" not in serialized
    assert "remote_url" not in serialized
    assert "url" not in serialized


def test_json_safe_bounds_depth_so_a_deep_result_cannot_exhaust_the_stack() -> None:
    payload: dict = {"leaf": "visible"}
    for _ in range(MAX_WALK_DEPTH + 10):
        payload = {"n": payload}

    rendered = json_dumps(json_safe(payload)).decode()

    assert DEPTH_EXCEEDED in rendered
    assert "visible" not in rendered


def test_json_safe_keeps_everything_above_the_ceiling() -> None:
    payload: dict = {"leaf": "visible"}
    for _ in range(MAX_WALK_DEPTH - 2):
        payload = {"n": payload}

    rendered = json_dumps(json_safe(payload)).decode()

    assert "visible" in rendered
    assert DEPTH_EXCEEDED not in rendered


def test_json_safe_survives_a_self_referential_result() -> None:
    circular: list = []
    circular.append(circular)

    rendered = json_dumps(json_safe({"prompts": circular})).decode()

    assert DEPTH_EXCEEDED in rendered
