from __future__ import annotations

import socket
from types import SimpleNamespace

import pytest

import graphon_runner_server
import revision_store
from graphon_runner_server import GraphonRunnerServer
from protocol import recv_frame

MINIMAL_WORKFLOW_DSL = """\
kind: app
app:
  name: load-revision-test
  mode: workflow
workflow:
  graph:
    nodes:
      - id: start
        data:
          type: start
          variables: []
      - id: end
        data:
          type: end
          outputs: []
    edges:
      - source: start
        target: end
"""

EMPTY_LOAD_PLAN = {
    "credential_slots": [],
    "env_vars": [],
    "secret_env_names": [],
    "template_secret_env_names": [],
}


def _load(data: dict) -> dict:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    try:
        peer.settimeout(2.0)
        server.outbound.start()
        server.load_revision({"request_id": "load-1", "data": data})
        frame = recv_frame(peer)
        assert frame["type"] == "load_result", frame
        return frame
    finally:
        server.outbound.close()
        server_sock.close()
        peer.close()


def _dsl_file(tmp_path, content: str = MINIMAL_WORKFLOW_DSL):
    dsl_file = tmp_path / "workflow.yaml"
    dsl_file.write_text(content, encoding="utf-8")
    return dsl_file


def test_missing_revision_id_is_rejected() -> None:
    frame = _load({"dsl_path": "/nonexistent"})
    assert frame["data"]["success"] is False
    assert frame["data"]["error"]["kind"] == "internal"
    assert frame["data"]["error"]["message"] == "revision_id is required"


def test_missing_dsl_path_field_is_rejected() -> None:
    frame = _load({"revision_id": "rev-1"})
    assert frame["data"]["success"] is False
    assert frame["data"]["error"]["kind"] == "runtime_unavailable"
    assert frame["data"]["error"]["message"] == "dsl_path does not exist"


def test_nonexistent_dsl_path_is_rejected() -> None:
    frame = _load({"revision_id": "rev-1", "dsl_path": "/no/such/file.yaml"})
    assert frame["data"]["success"] is False
    assert frame["data"]["error"]["kind"] == "runtime_unavailable"
    assert frame["data"]["error"]["message"] == "dsl_path does not exist"


def test_dsl_path_not_a_regular_file_is_rejected(tmp_path) -> None:
    frame = _load(
        {
            "revision_id": "rev-1",
            "dsl_path": str(tmp_path),
            "load_plan": EMPTY_LOAD_PLAN,
        }
    )
    assert frame["data"]["success"] is False
    assert frame["data"]["error"]["kind"] == "runtime_unavailable"
    assert frame["data"]["error"]["message"] == "dsl_path must be a regular file"


def test_dsl_content_read_error_is_rejected(tmp_path, monkeypatch) -> None:
    dsl_file = _dsl_file(tmp_path)
    real = revision_store.Path(dsl_file)

    class BoomPath:
        def exists(self) -> bool:
            return real.exists()

        def stat(self):
            return real.stat()

        def is_file(self) -> bool:
            return real.is_file()

        def read_text(self, encoding=None):
            raise OSError("read_text blew up")

    monkeypatch.setattr(revision_store, "Path", lambda _p: BoomPath())
    frame = _load(
        {
            "revision_id": "rev-1",
            "dsl_path": str(dsl_file),
            "load_plan": EMPTY_LOAD_PLAN,
        }
    )
    assert frame["data"]["success"] is False
    assert frame["data"]["error"]["kind"] == "runtime_unavailable"
    assert frame["data"]["error"]["message"].startswith("read DSL:")


def test_invalid_dsl_is_rejected(tmp_path) -> None:
    dsl_file = _dsl_file(tmp_path, "not: [valid, dsl")
    frame = _load(
        {
            "revision_id": "rev-1",
            "dsl_path": str(dsl_file),
            "load_plan": EMPTY_LOAD_PLAN,
        }
    )
    assert frame["data"]["success"] is False
    assert frame["data"]["error"]["kind"] == "revision_invalid"
    assert "invalid DSL" in frame["data"]["error"]["message"]


def test_unloadable_plan_is_rejected(tmp_path, monkeypatch) -> None:
    dsl_file = _dsl_file(tmp_path)
    monkeypatch.setattr(revision_store, "plan_not_loadable", lambda plan: True)
    frame = _load(
        {
            "revision_id": "rev-1",
            "dsl_path": str(dsl_file),
            "load_plan": EMPTY_LOAD_PLAN,
        }
    )
    assert frame["data"]["success"] is False
    assert frame["data"]["error"]["kind"] == "revision_invalid"
    assert frame["data"]["error"]["message"] == "DSL cannot be loaded"


def test_bad_load_plan_is_rejected(tmp_path) -> None:
    dsl_file = _dsl_file(tmp_path)
    frame = _load(
        {
            "revision_id": "rev-1",
            "dsl_path": str(dsl_file),
            "load_plan": {"bad": "shape"},
        }
    )
    assert frame["data"]["success"] is False
    assert frame["data"]["error"]["kind"] == "internal"
    assert "prepare DSL runtime" in frame["data"]["error"]["message"]


def _loading_server(data: dict) -> tuple[GraphonRunnerServer, dict]:
    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    try:
        peer.settimeout(2.0)
        server.outbound.start()
        server.load_revision({"request_id": "load-1", "data": data})
        return server, recv_frame(peer)
    finally:
        server.outbound.close()
        server_sock.close()
        peer.close()


def test_workflow_templates_are_planned_once_at_load(tmp_path) -> None:
    dsl_file = _dsl_file(tmp_path)
    template_file = tmp_path / "template.yaml"
    template_file.write_text(MINIMAL_WORKFLOW_DSL, encoding="utf-8")

    server, frame = _loading_server(
        {
            "revision_id": "rev-1",
            "dsl_path": str(dsl_file),
            "load_plan": EMPTY_LOAD_PLAN,
            "workflow_templates": [
                {
                    "id": "template-1",
                    "source_app_id": "app-1",
                    "source_app_name": "child app",
                    "source_workflow_id": "workflow-1",
                    "source_version": "1",
                    "dsl_path": str(template_file),
                }
            ],
            "workflow_tool_bindings": [
                {"tool_node_id": "tool-1", "callee_template_id": "template-1"}
            ],
        }
    )

    assert frame["data"]["success"] is True, frame
    revision = server.revisions.get("rev-1")
    assert revision is not None
    assert list(revision.templates) == ["template-1"]
    assert revision.templates["template-1"].document.graph_config is not None
    assert revision.tool_bindings == {("", "tool-1"): "template-1"}


def test_a_missing_workflow_template_fails_the_load(tmp_path) -> None:
    dsl_file = _dsl_file(tmp_path)

    _, frame = _loading_server(
        {
            "revision_id": "rev-1",
            "dsl_path": str(dsl_file),
            "load_plan": EMPTY_LOAD_PLAN,
            "workflow_templates": [
                {"id": "template-1", "dsl_path": str(tmp_path / "gone.yaml")}
            ],
        }
    )

    assert frame["data"]["success"] is False
    assert frame["data"]["error"]["kind"] == "runtime_unavailable"
    assert frame["data"]["error"]["message"] == (
        "workflow template template-1: dsl_path does not exist"
    )


def test_a_tool_binding_naming_an_absent_template_fails_the_load(tmp_path) -> None:
    dsl_file = _dsl_file(tmp_path)

    _, frame = _loading_server(
        {
            "revision_id": "rev-1",
            "dsl_path": str(dsl_file),
            "load_plan": EMPTY_LOAD_PLAN,
            "workflow_tool_bindings": [
                {"tool_node_id": "tool-1", "callee_template_id": "template-1"}
            ],
        }
    )

    assert frame["data"]["success"] is False
    assert frame["data"]["error"]["kind"] == "revision_invalid"
    assert "root/tool-1" in frame["data"]["error"]["message"]


def test_unexpected_exception_exits_worker_instead_of_rejecting(
    tmp_path, monkeypatch
) -> None:
    dsl_file = _dsl_file(tmp_path)

    calls: list[int] = []

    def fake_exit(code: int) -> None:
        calls.append(code)
        raise SystemExit(code)

    monkeypatch.setattr(graphon_runner_server, "os", SimpleNamespace(_exit=fake_exit))

    def boom(*_args, **_kwargs):
        raise RuntimeError("engine import machinery broke")

    monkeypatch.setattr(graphon_runner_server, "LoadedRevision", boom)

    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    try:
        with pytest.raises(SystemExit):
            server.load_revision(
                {
                    "request_id": "load-1",
                    "data": {
                        "revision_id": "rev-1",
                        "dsl_path": str(dsl_file),
                        "load_plan": EMPTY_LOAD_PLAN,
                    },
                },
            )
        assert calls == [1]
    finally:
        server_sock.close()
        peer.close()


def test_unexpected_exception_writes_traceback_to_stderr(
    tmp_path, monkeypatch, capsys
) -> None:
    dsl_file = _dsl_file(tmp_path)

    def fake_exit(code: int) -> None:
        raise SystemExit(code)

    monkeypatch.setattr(graphon_runner_server, "os", SimpleNamespace(_exit=fake_exit))

    def boom(*_args, **_kwargs):
        raise RuntimeError("engine import machinery broke")

    monkeypatch.setattr(graphon_runner_server, "LoadedRevision", boom)

    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    try:
        with pytest.raises(SystemExit):
            server.load_revision(
                {
                    "request_id": "load-1",
                    "data": {
                        "revision_id": "rev-1",
                        "dsl_path": str(dsl_file),
                        "load_plan": EMPTY_LOAD_PLAN,
                    },
                },
            )
        captured = capsys.readouterr()
        assert "Traceback" in captured.err
        assert "engine import machinery broke" in captured.err
    finally:
        server_sock.close()
        peer.close()
