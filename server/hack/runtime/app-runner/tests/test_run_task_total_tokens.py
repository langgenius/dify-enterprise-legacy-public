from __future__ import annotations

import socket
from typing import Any

import run_runtime
from graphon_runner_server import GraphonRunnerServer
from protocol import recv_frame

MINIMAL_WORKFLOW_DSL = """\
kind: app
app:
  name: total-tokens-test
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
          outputs:
            - variable: z
              value_selector: ["sys", "user_id"]
    edges:
      - source: start
        target: end
"""


def test_task_result_reports_accumulated_total_tokens(tmp_path, monkeypatch) -> None:
    dsl_file = tmp_path / "workflow.yaml"
    dsl_file.write_text(MINIMAL_WORKFLOW_DSL, encoding="utf-8")

    server_sock, peer = socket.socketpair()
    server = None
    try:
        peer.settimeout(10.0)
        server = GraphonRunnerServer(server_sock)
        server.outbound.start()
        server.pump.start()

        server.load_revision(
            {
                "request_id": "load-1",
                "data": {
                    "revision_id": "inst-1",
                    "dsl_path": str(dsl_file),
                    "load_plan": {
                        "credential_slots": [],
                        "env_vars": [],
                        "secret_env_names": [],
                        "template_secret_env_names": [],
                    },
                },
            },
        )
        load_result = recv_frame(peer)
        assert load_result["type"] == "load_result", load_result
        assert load_result["data"].get("success") is True, load_result

        real_build_engine = run_runtime.build_engine

        def build_engine_with_usage(*args: Any, **kwargs: Any) -> Any:
            engine = real_build_engine(*args, **kwargs)
            usage = engine.graph_runtime_state._llm_usage
            engine.graph_runtime_state._llm_usage = usage.model_copy(
                update={
                    "prompt_tokens": 30,
                    "completion_tokens": 12,
                    "total_tokens": 42,
                }
            )
            return engine

        monkeypatch.setattr(
            run_runtime,
            "build_engine",
            build_engine_with_usage,
        )

        server.run_task(
            {
                "request_id": "run-1",
                "data": {
                    "task_id": "task-1",
                    "workflow_run_id": "wr-1",
                    "workflow_id": "wf-1",
                    "revision_id": "inst-1",
                    "response_mode": "blocking",
                    "user_id": "user-123",
                    "user_from": "end-user",
                    "invoke_from": "web-app",
                    "payload": {"inputs": {}},
                    "run_secrets": {
                        "secret_env": {},
                        "template_secret_env": [],
                        "credentials": [],
                    },
                },
            },
        )

        frame = recv_frame(peer)
        while frame["type"] != "task_result":
            assert frame["type"] in {"task_event", "node_telemetry"}, frame
            frame = recv_frame(peer)

        result = frame["data"]["outcome"]
        assert result["status"] == "succeeded", frame
        assert result["total_tokens"] == 42, frame
        assert result["usage"]["prompt_tokens"] == 30, frame
        assert result["usage"]["completion_tokens"] == 12, frame
        assert result["usage"]["total_tokens"] == 42, frame
        assert result["outputs"]["z"] == "user-123", frame
    finally:
        if server is not None:
            server.outbound.close()
            server.pump.close()
        peer.close()
        server_sock.close()
