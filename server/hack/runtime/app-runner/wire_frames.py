from __future__ import annotations

from typing import Any

from frames import TaskFailureCode
from protocol import (
    task_error_frame,
    task_event_frame,
)

REQUEST_ID = "request-1"


def golden_frames() -> dict[str, dict[str, Any]]:
    frames: dict[str, dict[str, Any]] = {
        "task_event": task_event_frame(
            REQUEST_ID,
            "workflow_started",
            {
                "event": "workflow_started",
                "task_id": "task-1",
                "workflow_run_id": "run-1",
                "data": {"id": "run-1", "workflow_id": "workflow-1"},
            },
        ),
        "task_result": {
            "type": "task_result",
            "request_id": REQUEST_ID,
            "data": {
                "public_payload": {"task_id": "task-1", "workflow_run_id": "run-1"},
                "effective_inputs": {"query": "hello", "sys.user_id": "user-1"},
                "outcome": {
                    "id": "run-1",
                    "workflow_id": "workflow-1",
                    "status": "succeeded",
                    "outputs": {"answer": "done"},
                    "error": None,
                    "exceptions_count": 0,
                    "elapsed_time": 1.5,
                    "total_tokens": 7,
                    "total_steps": 2,
                    "created_at": 1,
                    "finished_at": 2,
                },
            },
        },
        "task_result_chat": {
            "type": "task_result",
            "request_id": REQUEST_ID,
            "data": {
                "effective_inputs": {"query": "hello", "sys.query": "hello"},
                "public_payload": {
                    "event": "workflow_finished",
                    "task_id": "task-1",
                    "workflow_run_id": "run-1",
                    "data": {"id": "run-1", "status": "succeeded"},
                    "conversation_id": "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
                    "message_id": "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
                    "created_at": 1,
                },
                "outcome": {
                    "id": "run-1",
                    "workflow_id": "workflow-1",
                    "status": "succeeded",
                    "outputs": {"answer": "done"},
                    "error": None,
                    "exceptions_count": 0,
                    "elapsed_time": 1.5,
                    "total_tokens": 7,
                    "total_steps": 2,
                    "created_at": 1,
                    "finished_at": 2,
                },
                "chat": {
                    "metadata": {"usage": {"total_tokens": 7}},
                    "request_started_at_unix_nano": 1_000_000_000,
                    "request_finished_at_unix_nano": 2_500_000_000,
                    "first_output_at_unix_nano": 1_400_000_000,
                    "last_output_at_unix_nano": 2_200_000_000,
                    "files": [
                        {
                            "id": "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee",
                            "kind": "tool",
                            "name": "chart.png",
                            "extension": ".png",
                            "mime_type": "image/png",
                            "size": 12,
                        }
                    ],
                    "variable_updates": [
                        {"name": "topic", "value_type": "string", "data": '"cats"'}
                    ],
                },
            },
        },
        "node_telemetry": {
            "type": "node_telemetry",
            "request_id": REQUEST_ID,
            "data": {
                "trace_run_id": "11111111-1111-4111-8111-111111111111",
                "workflow_run_id": "11111111-1111-4111-8111-111111111111",
                "workflow_id": "workflow-1",
                "workflow_version": "1.0.0",
                "app_id": "app-1",
                "parent_node_execution_id": "",
                "parent_workflow_run_id": "",
                "parent_app_id": "",
                "node_exec_id": "exec-1",
                "node_id": "tool",
                "node_index": 1,
                "node_type": "tool",
                "node_title": "Search",
                "status": "succeeded",
                "failed": False,
                "tool_name": "run",
                "plugin_name": "langgenius/search:1.0@test",
            },
        },
        "workflow_telemetry": {
            "type": "workflow_telemetry",
            "request_id": REQUEST_ID,
            "data": {
                "trace_run_id": "11111111-1111-4111-8111-111111111111",
                "workflow_run_id": "22222222-2222-4222-8222-222222222222",
                "workflow_id": "workflow-child",
                "workflow_version": "1.0.0",
                "app_id": "app-child",
                "parent_node_execution_id": "33333333-3333-4333-8333-333333333333",
                "parent_workflow_run_id": "11111111-1111-4111-8111-111111111111",
                "parent_app_id": "app-1",
                "status": "succeeded",
                "failed": False,
                "error": None,
                "start_ns": 1_000_000_000,
                "end_ns": 2_000_000_000,
                "total_steps": 2,
                "prompt_tokens": 3,
                "completion_tokens": 4,
                "total_tokens": 7,
                "inputs": {"sys.app_id": "app-child"},
                "outputs": {"answer": "done"},
            },
        },
        "load_result_success": {
            "type": "load_result",
            "request_id": REQUEST_ID,
            "data": {"success": True},
        },
        "load_result_failure": {
            "type": "load_result",
            "request_id": REQUEST_ID,
            "data": {
                "success": False,
                "error": {"kind": "revision_invalid", "message": "invalid DSL"},
            },
        },
        "ack": {"type": "ack", "request_id": REQUEST_ID},
        "pong": {"type": "pong", "request_id": REQUEST_ID},
    }
    frames.update(
        {
            f"task_error_{code.value}": task_error_frame(REQUEST_ID, code, "boom")
            for code in TaskFailureCode
        }
    )
    return frames
