#!/usr/bin/env python3
from __future__ import annotations

import json
import os
import signal
import socket
import sys
import traceback
from collections.abc import Callable
from contextlib import suppress
from dataclasses import dataclass
from typing import NoReturn, Protocol

ChildEntry = Callable[[str, int], None]


class _ControlConnection(Protocol):
    def recv(self, size: int, /) -> bytes: ...

    def sendall(self, payload: bytes, /) -> None: ...

    def close(self) -> None: ...


class _CloseableFD(Protocol):
    def close(self) -> None: ...


@dataclass(frozen=True, slots=True)
class _Child:
    handle: str
    pid: int


_libc_path_cache: str | None = None


def _resolve_libc_path() -> str:
    # find_library may shell out to ldconfig/gcc, so this must run exactly once
    # in the fork-server parent and never in a forked child.
    import ctypes.util

    path = ctypes.util.find_library("c")
    if path is None:
        msg = "unable to resolve libc"
        raise RuntimeError(msg)
    return path


def _prepare_libc() -> None:
    global _libc_path_cache
    if sys.platform != "linux":
        return
    _libc_path_cache = _resolve_libc_path()


def _load_libc():
    import ctypes

    if _libc_path_cache is None:
        msg = "libc path not resolved; _prepare_libc() must run in the parent"
        raise RuntimeError(msg)
    return ctypes.CDLL(_libc_path_cache, use_errno=True)


def _set_pdeathsig() -> None:
    if sys.platform != "linux":
        return
    import ctypes

    PR_SET_PDEATHSIG = 1
    libc = _load_libc()
    if libc.prctl(PR_SET_PDEATHSIG, signal.SIGKILL, 0, 0, 0) != 0:
        raise OSError(ctypes.get_errno(), "prctl(PR_SET_PDEATHSIG)")
    # Already reparented means the parent died between fork and prctl, so the
    # death signal will never arrive.
    if os.getppid() == 1:
        os._exit(1)


def _run_child(
    child_entry: ChildEntry, sock_path: str, worker_id: int, close_fds
) -> NoReturn:
    rc = 0
    try:
        signal.signal(signal.SIGCHLD, signal.SIG_DFL)
        _set_pdeathsig()
        for fd in close_fds:
            with suppress(OSError):
                fd.close()
        child_entry(sock_path, int(worker_id))
    except BaseException:
        with suppress(OSError):
            os.write(2, b"fork child startup failed\n")
            os.write(2, traceback.format_exc().encode("utf-8", "replace"))
        rc = 1
    os._exit(rc)


class _ForkServer:
    # spawn, terminate and reap run only on the control loop, never in a signal
    # handler: that serialization is what closes the PID-reuse race.

    def __init__(self, child_entry: ChildEntry) -> None:
        self._child_entry = child_entry
        self._children: dict[int, _Child] = {}
        self._seq = 0

    def _new_handle(self) -> str:
        self._seq += 1
        return f"{os.getpid()}-{self._seq}"

    def reap(self) -> None:
        while True:
            try:
                pid, _ = os.waitpid(-1, os.WNOHANG)
            except ChildProcessError:
                return
            if pid == 0:
                return
            self._forget_pid(pid)

    def _forget_pid(self, pid: int) -> None:
        for worker_id, child in list(self._children.items()):
            if child.pid == pid:
                del self._children[worker_id]

    def _kill_and_reap(self, pid: int) -> bool:
        # The waitpid must stay synchronous with the kill, or a later spawn can
        # reuse this pid before it is reaped.
        try:
            os.kill(pid, signal.SIGKILL)
        except ProcessLookupError:
            return False
        with suppress(ChildProcessError):
            os.waitpid(pid, 0)
        return True

    def spawn(self, sock_path: str, worker_id: int, close_fds=()) -> dict:
        self.reap()
        stale = self._children.pop(worker_id, None)
        if stale is not None:
            self._kill_and_reap(stale.pid)
        try:
            pid = os.fork()
        except OSError as exc:
            return {"ok": False, "error": f"fork failed: {exc}"}
        if pid == 0:
            _run_child(self._child_entry, sock_path, worker_id, close_fds)
        handle = self._new_handle()
        self._children[worker_id] = _Child(handle=handle, pid=pid)
        return {"ok": True, "pid": pid, "handle": handle}

    def terminate(self, worker_id: int, handle: str) -> dict:
        self.reap()
        child = self._children.get(worker_id)
        if child is None or child.handle != handle:
            return {"ok": True, "status": "exited"}
        killed = self._kill_and_reap(child.pid)
        self._children.pop(worker_id, None)
        return {"ok": True, "status": "killed" if killed else "exited"}

    def dispatch_spawn(self, req: dict, close_fds=()) -> dict:
        sock_path = req.get("socket")
        worker_id = req.get("worker_id")
        if (
            not isinstance(sock_path, str)
            or not sock_path
            or not isinstance(worker_id, int)
        ):
            return {"ok": False, "error": "invalid spawn request"}
        return self.spawn(sock_path, worker_id, close_fds=close_fds)

    def dispatch_terminate(self, req: dict) -> dict:
        worker_id = req.get("worker_id")
        handle = req.get("handle")
        if not isinstance(worker_id, int) or not isinstance(handle, str):
            return {"ok": False, "error": "invalid terminate request"}
        return self.terminate(worker_id, handle)

    def dispatch(self, req: dict, close_fds=()) -> dict:
        cmd = req.get("cmd")
        if cmd == "spawn":
            return self.dispatch_spawn(req, close_fds=close_fds)
        if cmd == "terminate":
            return self.dispatch_terminate(req)
        return {"ok": False, "error": f"unknown cmd {cmd!r}"}


def _write_response(conn: _ControlConnection, resp: dict) -> bool:
    try:
        conn.sendall((json.dumps(resp) + "\n").encode())
    except OSError:
        return False
    return True


def run_fork_server(
    control_socket_path: str,
    child_entry: ChildEntry,
    *,
    pre_fork: Callable[[], None] | None = None,
) -> None:
    _prepare_libc()
    if pre_fork is not None:
        pre_fork()

    server = _ForkServer(child_entry)

    lsock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    with suppress(FileNotFoundError):
        os.unlink(control_socket_path)
    lsock.bind(control_socket_path)
    lsock.listen(16)

    try:
        sys.stdout.write("FORK_SERVER_READY\n")
        sys.stdout.flush()
    except Exception:
        pass

    while True:
        conn, _ = lsock.accept()
        _serve_control_conn(server, conn, lsock)


def _serve_control_conn(
    server: _ForkServer, conn: _ControlConnection, lsock: _CloseableFD
) -> None:
    buf = b""
    try:
        while True:
            try:
                chunk = conn.recv(65536)
            except OSError:
                return
            if not chunk:
                return
            buf += chunk
            while b"\n" in buf:
                line, buf = buf.split(b"\n", 1)
                if not line.strip():
                    continue
                try:
                    req = json.loads(line)
                except Exception:
                    if not _write_response(
                        conn, {"ok": False, "error": "invalid json"}
                    ):
                        return
                    continue
                if not isinstance(req, dict):
                    if not _write_response(
                        conn, {"ok": False, "error": "request must be an object"}
                    ):
                        return
                    continue
                try:
                    resp = server.dispatch(req, close_fds=(conn, lsock))
                except (TypeError, ValueError):
                    resp = {"ok": False, "error": "invalid request"}
                if not _write_response(conn, resp):
                    return
    finally:
        with suppress(OSError):
            conn.close()
