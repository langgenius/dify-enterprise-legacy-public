from __future__ import annotations

import os
from pathlib import Path

from graphon.file.runtime import set_workflow_file_runtime
from graphon.http import set_http_client

from ssrf_proxy import outbound_http_client
from workflow_file_runtime import AppRunnerWorkflowFileRuntime

SCRIPT_DIR = Path(__file__).resolve().parent
SLIM_BINARY_ENV = "APPRUNNER_SLIM_BINARY"
SLIM_PLUGIN_FOLDER_ENV = "APPRUNNER_SLIM_PLUGIN_FOLDER"

SLIM_BINARY = (
    Path(os.environ.get(SLIM_BINARY_ENV, SCRIPT_DIR / "slim")).expanduser().resolve()
)
SLIM_PLUGIN_FOLDER = (
    Path(os.environ.get(SLIM_PLUGIN_FOLDER_ENV, SCRIPT_DIR / ".slim" / "plugins"))
    .expanduser()
    .resolve()
)


def configure_runtime() -> None:
    if SLIM_BINARY.is_file():
        os.environ.setdefault("SLIM_BINARY_PATH", str(SLIM_BINARY))
    os.environ.setdefault("SLIM_PLUGIN_FOLDER", str(SLIM_PLUGIN_FOLDER))
    set_workflow_file_runtime(AppRunnerWorkflowFileRuntime())
    set_http_client(outbound_http_client())
