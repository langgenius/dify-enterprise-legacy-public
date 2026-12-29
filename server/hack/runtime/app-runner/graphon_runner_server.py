#!/usr/bin/env python3
from __future__ import annotations

import argparse
import logging
import os
import queue
import socket
import sys
import threading
import time
import traceback
from typing import Any, override

from graphon.graph_engine.entities.commands import AbortCommand

from bootstrap import configure_runtime
from frames import (
    LoadedRevision,
    LoadFailureKind,
    LoadRevisionRequest,
    ProtocolContractError,
    RunTaskRequest,
    TaskFailureCode,
    require_object,
    require_string,
)
from protocol import (
    FrameStreamDesyncError,
    OutboundQueue,
    recv_frame,
    task_error_frame,
)
from revision_store import (
    DslPlanError,
    RevisionStore,
    bind_workflow_tool_bindings,
    plan_dsl,
    plan_workflow_templates,
    workflow_template_identities,
)
from run_lane import RunLane
from run_runtime import (
    build_response_converter,
    build_run_engine,
    run_chat_turn,
    stream_run_events,
    terminal_frames,
)
from run_secrets import parse_load_plan, parse_run_secrets
from telemetry_transport import RequestTelemetryAdapter, TelemetryPump
from workflow_tool import WorkflowTools

NODE_TELEMETRY_ENV = "APPRUNNER_NODE_TELEMETRY"
LOG_LEVEL_ENV = "APPRUNNER_LOG_LEVEL"
WORKER_SOCKET_ENV = "APPRUNNER_WORKER_SOCKET"
WORKER_ID_ENV = "APPRUNNER_WORKER_ID"

logger = logging.getLogger(__name__)


def node_telemetry_enabled(value: str) -> bool:
    return value.strip().lower() != "off"


def execute_failure_message(error: Exception) -> str:
    # Exception content stays off the wire: this path catches setup and protocol
    # failures whose messages can quote run secrets. Real workflow failures reach
    # the client through the terminal frame with graphon's error string.
    return f"workflow execution failed: {type(error).__name__}"


NODE_TELEMETRY_ENABLED = node_telemetry_enabled(os.environ.get(NODE_TELEMETRY_ENV, ""))


class GraphonRunnerServer:
    def __init__(self, conn: socket.socket) -> None:
        self.conn = conn
        self.revisions = RevisionStore()

        self.outbound = OutboundQueue(conn)
        self.pump = TelemetryPump(self.outbound)

        self._control_q: queue.Queue[dict[str, Any]] = queue.Queue()
        self._run_q: queue.Queue[dict[str, Any]] = queue.Queue(maxsize=1)
        self._control_thread = threading.Thread(
            target=self._control_loop,
            name="ipc-control",
            daemon=True,
        )
        self._run_thread = threading.Thread(
            target=self._run_loop,
            name="ipc-run",
            daemon=True,
        )
        self.run_lane = RunLane()

    def serve(self) -> None:
        self.outbound.start()
        self.pump.start()
        self._control_thread.start()
        self._run_thread.start()

        while True:
            try:
                frame = recv_frame(self.conn)
            except EOFError:
                return
            except FrameStreamDesyncError:
                logger.exception("inbound stream desynchronized; exiting")
                os._exit(1)
            except ValueError:
                logger.exception("malformed inbound frame")
                raise
            try:
                frame_type = frame.get("type")
                request_id = require_string(frame, "request_id", frame_type=frame_type)

                if frame_type == "ping":
                    self.outbound.send_control(
                        {"type": "pong", "request_id": request_id},
                    )
                elif frame_type == "cancel_task":
                    self._handle_cancel(request_id)
                elif frame_type == "load_revision" or frame_type == "unload_revision":
                    self._control_q.put(frame)
                elif frame_type == "run_task":
                    self._accept_run_task(frame, request_id)
                else:
                    raise ProtocolContractError(f"unknown frame type: {frame_type!r}")
            except ProtocolContractError:
                logger.exception("inbound frame violates the wire contract")
                os._exit(1)

    def _accept_run_task(self, frame: dict[str, Any], request_id: str) -> None:
        if not self.run_lane.accept(request_id):
            self._reject_busy(request_id)
            return
        try:
            self._run_q.put_nowait(frame)
        except queue.Full:
            self.run_lane.release(request_id)
            self._reject_busy(request_id)

    def _reject_busy(self, request_id: str) -> None:
        self.send_task_error(
            request_id,
            TaskFailureCode.WORKER_BUSY,
            "worker already has an in-flight run",
        )

    def _handle_cancel(self, request_id: str) -> None:
        found, channel = self.run_lane.cancel(request_id)
        if not found:
            logger.debug("cancel_task for unknown run: %s", request_id)
            return
        if channel is None:
            logger.debug("cancel_task parked for unregistered run: %s", request_id)
            return
        channel.send_command(AbortCommand(reason="cancelled by client"))

    def _control_loop(self) -> None:
        while True:
            try:
                frame = self._control_q.get()
                frame_type = frame.get("type")
                if frame_type == "unload_revision":
                    data = require_object(frame, "data", frame_type=frame_type)
                    self.revisions.unload(str(data.get("revision_id", "")))
                    self.outbound.send_control(
                        {
                            "type": "ack",
                            "request_id": require_string(
                                frame, "request_id", frame_type=frame_type
                            ),
                        },
                    )
                else:
                    self.load_revision(frame)
            except ProtocolContractError:
                logger.exception("control frame violates the wire contract")
                os._exit(1)
            except Exception:
                logger.exception("control loop failed; exiting")
                os._exit(1)

    def _run_loop(self) -> None:
        while True:
            try:
                frame = self._run_q.get()
                request_id = require_string(
                    frame, "request_id", frame_type=frame.get("type")
                )
                try:
                    self.run_task(frame)
                finally:
                    self.run_lane.release(request_id)
            except ProtocolContractError:
                logger.exception("run frame violates the wire contract")
                os._exit(1)
            except Exception:
                logger.exception("run loop failed; exiting")
                os._exit(1)

    def load_revision(self, frame: dict[str, Any]) -> None:
        try:
            self._load_revision(frame)
        except ProtocolContractError:
            logger.exception("load frame violates the wire contract")
            os._exit(1)
        except Exception:
            traceback.print_exc()
            os._exit(1)

    def _load_revision(self, frame: dict[str, Any]) -> None:
        request = LoadRevisionRequest.from_frame(frame)
        if not request.revision_id:
            self.send_load_error(
                request.request_id,
                LoadFailureKind.INTERNAL,
                "revision_id is required",
            )
            return
        try:
            plan = plan_dsl(request.dsl_path)
            templates = plan_workflow_templates(request.workflow_templates)
            template_identities = workflow_template_identities(
                request.workflow_templates
            )
            tool_bindings = bind_workflow_tool_bindings(
                request.workflow_tool_bindings,
                templates,
            )
        except DslPlanError as error:
            self.send_load_error(request.request_id, error.kind, str(error))
            return

        try:
            load_plan = parse_load_plan(request.load_plan)
        except Exception as error:
            self.send_load_error(
                request.request_id,
                LoadFailureKind.INTERNAL,
                f"prepare DSL runtime: {error}",
            )
            return

        revision = LoadedRevision(
            app_id=request.app_id,
            app_name=request.app_name,
            environment_id=request.environment_id,
            tenant_id=request.tenant_id,
            workspace_name=request.workspace_name,
            source_version_id=request.source_version_id,
            source_version=request.source_version,
            deployment_id=request.deployment_id,
            plan=plan,
            load_plan=load_plan,
            templates=templates,
            template_identities=template_identities,
            tool_bindings=tool_bindings,
        )
        self.revisions.load(request.revision_id, revision)
        self.outbound.send_control(
            {
                "type": "load_result",
                "request_id": request.request_id,
                "data": {"success": True},
            },
        )

    def run_task(self, frame: dict[str, Any]) -> None:
        request = RunTaskRequest.from_frame(frame)
        revision = self._loaded_revision(request)
        if revision is None:
            return

        telemetry_adapter: RequestTelemetryAdapter | None = None
        try:
            run_inputs = parse_run_secrets(request.run_secrets, revision.load_plan)
            chat = run_chat_turn(request)
            workflow_tools = WorkflowTools(
                templates=revision.templates,
                bindings=revision.tool_bindings,
                environment_variables=run_inputs.template_environment_variables,
                template_identities=revision.template_identities,
            )
            engine, telemetry_adapter = build_run_engine(
                request,
                revision,
                run_inputs,
                self.run_lane,
                self.pump,
                node_telemetry_enabled=NODE_TELEMETRY_ENABLED,
                chat=chat,
                workflow_tools=workflow_tools,
            )
            converter = build_response_converter(request, revision, engine, chat)
            final_event = stream_run_events(
                request,
                engine,
                converter,
                self.outbound,
                workflow_tools,
            )
            if final_event is None:
                msg = "workflow produced no events"
                raise RuntimeError(msg)
            preceding, terminal = terminal_frames(
                request, converter, final_event, engine, revision, chat
            )
            for frame in preceding:
                self.outbound.send_event(frame)
            self.pump.flush_barrier()
            self.outbound.send_terminal(terminal)
        except Exception as error:
            logger.exception(
                "workflow execution failed: request_id=%s",
                request.request_id,
            )
            self.send_task_error(
                request.request_id,
                TaskFailureCode.WORKFLOW_EXECUTE_FAILED,
                execute_failure_message(error),
            )
        finally:
            if telemetry_adapter is not None:
                telemetry_adapter.close()

    def _loaded_revision(self, request: RunTaskRequest) -> LoadedRevision | None:
        revision = self.revisions.get(request.revision_id)
        if revision is None:
            self.send_task_error(
                request.request_id,
                TaskFailureCode.REVISION_NOT_LOADED,
                "revision is not loaded",
            )
        return revision

    def send_load_error(
        self,
        request_id: str,
        kind: LoadFailureKind,
        message: str,
    ) -> None:
        self.outbound.send_control(
            {
                "type": "load_result",
                "request_id": request_id,
                "data": {
                    "success": False,
                    "error": {"kind": kind.value, "message": message},
                },
            },
        )

    def send_task_error(
        self, request_id: str, code: TaskFailureCode, message: str
    ) -> None:
        self.pump.flush_barrier()
        self.outbound.send_terminal(task_error_frame(request_id, code, message))


def connect(socket_path: str) -> socket.socket:
    for _ in range(50):
        conn = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        try:
            conn.connect(socket_path)
            return conn
        except OSError:
            conn.close()
            time.sleep(0.02)
    conn = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    conn.connect(socket_path)
    return conn


def _worker_entry(socket_path: str, worker_id: int) -> None:
    os.environ[WORKER_SOCKET_ENV] = socket_path
    os.environ[WORKER_ID_ENV] = str(worker_id)
    with connect(socket_path) as conn:
        GraphonRunnerServer(conn).serve()


class _WorkerIdFilter(logging.Filter):
    @override
    def filter(self, record: logging.LogRecord) -> bool:
        record.worker = os.environ.get(WORKER_ID_ENV, "-")
        return True


def configure_logging() -> None:
    # stderr, never stdout: the fork server writes its readiness handshake there.
    handler = logging.StreamHandler(sys.stderr)
    handler.addFilter(_WorkerIdFilter())
    logging.basicConfig(
        level=os.environ.get(LOG_LEVEL_ENV, "WARNING").upper(),
        format="%(asctime)s %(levelname)s [worker=%(worker)s] %(name)s %(message)s",
        handlers=[handler],
    )


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--socket")
    parser.add_argument("--worker-id")
    parser.add_argument("--fork-server", action="store_true")
    parser.add_argument("--control-socket")
    args = parser.parse_args()

    configure_logging()
    configure_runtime()

    if args.fork_server:
        import gc

        from forkserver import run_fork_server

        if not args.control_socket:
            parser.error("--fork-server requires --control-socket")

        def _pre_fork() -> None:
            # Freezing keeps GC from walking (and so dirtying) the imported
            # graphon pages, which is what keeps them shared copy-on-write.
            gc.collect()
            gc.freeze()

        run_fork_server(args.control_socket, _worker_entry, pre_fork=_pre_fork)
        return

    if not args.socket or args.worker_id is None:
        parser.error("--socket and --worker-id are required")
    _worker_entry(args.socket, int(args.worker_id))


if __name__ == "__main__":
    main()
