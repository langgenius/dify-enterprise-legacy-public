import json
import os
import subprocess
import sys
import threading
from collections.abc import Iterator
from http import HTTPStatus
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

import pytest

APP_RUNNER_DIR = Path(__file__).resolve().parent.parent
if str(APP_RUNNER_DIR) not in sys.path:
    sys.path.insert(0, str(APP_RUNNER_DIR))

_SANDBOX_PATH = "/v1/sandbox/run"
_SANDBOX_TIMEOUT_SECONDS = 30


@pytest.fixture(autouse=True, scope="session")
def _configure_runtime() -> None:
    # Imported here, not at module scope: the sys.path insert above is what
    # makes it importable.
    from bootstrap import configure_runtime

    configure_runtime()


class _SandboxHandler(BaseHTTPRequestHandler):
    """Minimal stand-in for dify-sandbox's ``/v1/sandbox/run`` endpoint.

    Tenant templates are rendered inside the sandbox, so the workflow tests
    need an endpoint that actually executes the program it is handed. The
    handler runs the program in a local interpreter and mirrors the real
    response envelope, including the ``error`` field the client checks.
    """

    def do_POST(self) -> None:
        if self.path != _SANDBOX_PATH:
            self._send_json(HTTPStatus.NOT_FOUND, {"message": "unknown path"})
            return
        length = int(self.headers.get("Content-Length", "0"))
        try:
            request = json.loads(self.rfile.read(length))
        except ValueError:
            self._send_json(HTTPStatus.BAD_REQUEST, {"message": "invalid json"})
            return
        self._send_json(HTTPStatus.OK, _run_program(request))

    def log_message(self, format: str, *args: object) -> None:
        _ = format, args

    def _send_json(self, status: HTTPStatus, payload: dict[str, object]) -> None:
        body = json.dumps(payload).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


def _run_program(request: object) -> dict[str, object]:
    if not isinstance(request, dict):
        return {"code": 1, "message": "request must be an object"}
    if request.get("language") != "python3":
        return {"code": 1, "message": "only python3 is supported"}
    code = request.get("code")
    if not isinstance(code, str):
        return {"code": 1, "message": "code must be a string"}
    try:
        completed = subprocess.run(
            [sys.executable, "-"],
            input=code,
            capture_output=True,
            text=True,
            timeout=_SANDBOX_TIMEOUT_SECONDS,
            check=False,
        )
    except subprocess.TimeoutExpired:
        return {
            "code": 0,
            "data": {
                "stdout": "",
                "stderr": "",
                "error": f"process exceeded {_SANDBOX_TIMEOUT_SECONDS}s",
                "exit_code": -1,
            },
        }
    error = ""
    if completed.returncode != 0:
        error = f"process exited with code {completed.returncode}\n{completed.stderr}"
    return {
        "code": 0,
        "data": {
            "stdout": completed.stdout,
            "stderr": completed.stderr,
            "error": error,
            "exit_code": completed.returncode,
        },
    }


@pytest.fixture(autouse=True, scope="session")
def _sandbox_service() -> Iterator[None]:
    """Point the worker's code execution settings at the stand-in sandbox."""
    server = ThreadingHTTPServer(("127.0.0.1", 0), _SandboxHandler)
    server.daemon_threads = True
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    host, port = server.server_address[:2]
    previous_endpoint = os.environ.get("APPRUNNER_CODE_EXECUTION_ENDPOINT")
    previous_key = os.environ.get("APPRUNNER_CODE_EXECUTION_API_KEY")
    os.environ["APPRUNNER_CODE_EXECUTION_ENDPOINT"] = f"http://{host}:{port}"
    os.environ["APPRUNNER_CODE_EXECUTION_API_KEY"] = "test-sandbox-key"
    try:
        yield
    finally:
        _restore_env("APPRUNNER_CODE_EXECUTION_ENDPOINT", previous_endpoint)
        _restore_env("APPRUNNER_CODE_EXECUTION_API_KEY", previous_key)
        server.shutdown()
        server.server_close()
        thread.join(timeout=5)


def _restore_env(name: str, previous: str | None) -> None:
    if previous is None:
        os.environ.pop(name, None)
    else:
        os.environ[name] = previous
