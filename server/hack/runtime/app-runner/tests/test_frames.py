from __future__ import annotations

import pytest

from frames import (
    LoadRevisionRequest,
    ProtocolContractError,
    RunTaskRequest,
    require_bool,
    require_object,
    require_string,
)


def _run_frame(**data_overrides: object) -> dict:
    data = {
        "task_id": "task-1",
        "workflow_run_id": "wr-1",
        "workflow_id": "wf-1",
        "revision_id": "rev-1",
        "response_mode": "blocking",
        "payload": {"inputs": {}},
        "run_secrets": {"secret_env": {}, "template_secret_env": [], "credentials": []},
    }
    data.update(data_overrides)
    return {"type": "run_task", "request_id": "run-1", "data": data}


def test_missing_request_id_raises_contract_error() -> None:
    frame = _run_frame()
    del frame["request_id"]
    with pytest.raises(ProtocolContractError, match="request_id"):
        RunTaskRequest.from_frame(frame)


def test_missing_data_raises_contract_error() -> None:
    frame = _run_frame()
    del frame["data"]
    with pytest.raises(ProtocolContractError, match="data"):
        RunTaskRequest.from_frame(frame)


def test_load_revision_missing_request_id_raises_contract_error() -> None:
    frame = {"type": "load_revision", "data": {"revision_id": "rev-1"}}
    with pytest.raises(ProtocolContractError, match="request_id"):
        LoadRevisionRequest.from_frame(frame)


def test_load_revision_missing_data_raises_contract_error() -> None:
    frame = {"type": "load_revision", "request_id": "load-1"}
    with pytest.raises(ProtocolContractError, match="data"):
        LoadRevisionRequest.from_frame(frame)


def test_wrong_type_request_id_raises_contract_error() -> None:
    frame = _run_frame()
    frame["request_id"] = 42
    with pytest.raises(ProtocolContractError, match="request_id"):
        RunTaskRequest.from_frame(frame)


def test_wrong_type_data_raises_contract_error() -> None:
    frame = _run_frame()
    frame["data"] = "not-an-object"
    with pytest.raises(ProtocolContractError, match="data"):
        RunTaskRequest.from_frame(frame)


def test_wrong_type_content_enabled_raises_contract_error() -> None:
    frame = _run_frame(content_enabled="true")
    with pytest.raises(ProtocolContractError, match="content_enabled"):
        RunTaskRequest.from_frame(frame)


def test_missing_max_execution_steps_defaults_to_the_dify_value() -> None:
    assert RunTaskRequest.from_frame(_run_frame()).max_execution_steps == 500
    request = RunTaskRequest.from_frame(_run_frame(max_execution_steps=12))
    assert request.max_execution_steps == 12


def test_missing_content_enabled_defaults_to_false() -> None:
    frame = _run_frame()
    assert "content_enabled" not in frame["data"]
    request = RunTaskRequest.from_frame(frame)
    assert request.content_enabled is False


def test_require_string_rejects_empty_string() -> None:
    with pytest.raises(ProtocolContractError):
        require_string({"request_id": ""}, "request_id")


def test_require_object_rejects_non_dict() -> None:
    with pytest.raises(ProtocolContractError):
        require_object({"data": []}, "data")


def test_require_bool_without_default_raises_when_missing() -> None:
    with pytest.raises(ProtocolContractError):
        require_bool({}, "content_enabled")


def test_require_bool_rejects_non_bool_when_present() -> None:
    with pytest.raises(ProtocolContractError):
        require_bool({"content_enabled": 1}, "content_enabled")


def test_require_bool_returns_default_when_missing() -> None:
    assert require_bool({}, "content_enabled", default=False) is False
