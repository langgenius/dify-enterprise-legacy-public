from __future__ import annotations

import ctypes
import ctypes.util
import json
import os
import signal
import socket
import time
from contextlib import suppress

import pytest

import forkserver
from forkserver import _ForkServer, _run_child, _serve_control_conn


@pytest.fixture(autouse=True)
def _prepare_libc_in_parent() -> None:
    # The fork-server child resolves libc from the parent's cache (never from
    # the child: find_library may shell out). Production calls _prepare_libc()
    # in run_fork_server(); tests construct _ForkServer directly, so they must
    # prime the cache themselves.
    forkserver._prepare_libc()


def _block_forever(sock_path: str, worker_id: int) -> None:
    while True:
        time.sleep(3600)


def _exit_now(sock_path: str, worker_id: int) -> None:
    return


def _read_all(fd: int) -> bytes:
    chunks = []
    while True:
        chunk = os.read(fd, 4096)
        if not chunk:
            return b"".join(chunks)
        chunks.append(chunk)


def test_child_entry_failure_writes_traceback_and_exits_nonzero():
    read_fd, write_fd = os.pipe()

    def fail_at_startup(sock_path: str, worker_id: int) -> None:
        os.dup2(write_fd, 2)
        os.close(write_fd)
        raise RuntimeError(f"connect refused for {sock_path} and worker {worker_id}")

    srv = _ForkServer(fail_at_startup)
    try:
        spawned = srv.spawn("/tmp/failing-worker.sock", 17)
        os.close(write_fd)
        write_fd = -1

        _, status = os.waitpid(spawned["pid"], 0)
        diagnostic = _read_all(read_fd)
        srv._children.clear()

        assert os.waitstatus_to_exitcode(status) != 0
        assert diagnostic.startswith(b"fork child startup failed\n")
        assert b"Traceback (most recent call last)" in diagnostic
        assert (
            b"RuntimeError: connect refused for /tmp/failing-worker.sock" in diagnostic
        )
    finally:
        if write_fd >= 0:
            os.close(write_fd)
        os.close(read_fd)
        _drain(srv)


def test_pdeathsig_setup_failure_writes_traceback_and_exits_nonzero(monkeypatch):
    def fail_pdeathsig() -> None:
        raise OSError("prctl failed")

    monkeypatch.setattr("forkserver._set_pdeathsig", fail_pdeathsig)
    read_fd, write_fd = os.pipe()
    pid = os.fork()
    if pid == 0:
        os.close(read_fd)
        os.dup2(write_fd, 2)
        os.close(write_fd)
        _run_child(_exit_now, "/tmp/ignored.sock", 1, ())

    os.close(write_fd)
    try:
        _, status = os.waitpid(pid, 0)
        diagnostic = _read_all(read_fd)

        assert os.waitstatus_to_exitcode(status) != 0
        assert diagnostic.startswith(b"fork child startup failed\n")
        assert b"OSError: prctl failed" in diagnostic
    finally:
        os.close(read_fd)


def test_parent_resolves_libc_once_and_child_loads_the_cached_path(monkeypatch):
    seen = {}

    def fake_find_library(name: str) -> str:
        seen["query"] = name
        return "libc.musl-aarch64.so.1"

    def fake_cdll(name: str, use_errno: bool = False):
        seen["loaded"] = name
        return object()

    monkeypatch.setattr(ctypes.util, "find_library", fake_find_library)
    monkeypatch.setattr(ctypes, "CDLL", fake_cdll)

    path = forkserver._resolve_libc_path()
    monkeypatch.setattr(forkserver, "_libc_path_cache", path)
    forkserver._load_libc()

    assert seen == {"query": "c", "loaded": "libc.musl-aarch64.so.1"}


def test_libc_resolution_fails_when_libc_is_unresolved(monkeypatch):
    monkeypatch.setattr(ctypes.util, "find_library", lambda _name: None)

    with pytest.raises(RuntimeError, match="unable to resolve libc"):
        forkserver._resolve_libc_path()


def test_load_libc_raises_if_parent_never_resolved(monkeypatch):
    monkeypatch.setattr(forkserver, "_libc_path_cache", None)

    with pytest.raises(RuntimeError, match="libc path not resolved"):
        forkserver._load_libc()


def test_child_pdeathsig_path_never_calls_find_library(monkeypatch):
    find_library_calls = []

    def poisoned_find_library(name: str) -> str:
        find_library_calls.append(name)
        raise AssertionError("find_library must not be called from the child path")

    class _FakeLibc:
        def prctl(self, *args) -> int:
            return 0

    cdll_calls = []

    def fake_cdll(name: str, use_errno: bool = False):
        cdll_calls.append(name)
        return _FakeLibc()

    monkeypatch.setattr(ctypes.util, "find_library", poisoned_find_library)
    monkeypatch.setattr(ctypes, "CDLL", fake_cdll)
    monkeypatch.setattr(forkserver.sys, "platform", "linux")
    monkeypatch.setattr(forkserver, "_libc_path_cache", "cached-libc.so.6")

    forkserver._set_pdeathsig()

    assert find_library_calls == []
    assert cdll_calls == ["cached-libc.so.6"]


def _alive(pid: int) -> bool:
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    except PermissionError:
        return True
    return True


def _drain(srv: _ForkServer) -> None:
    for child in list(srv._children.values()):
        with suppress(ProcessLookupError):
            os.kill(child.pid, signal.SIGKILL)
        with suppress(ChildProcessError):
            os.waitpid(child.pid, 0)
    srv._children.clear()


@pytest.fixture
def server_block():
    srv = _ForkServer(_block_forever)
    try:
        yield srv
    finally:
        _drain(srv)


def test_spawn_returns_handle_and_tracks_child(server_block):
    resp = server_block.spawn("/tmp/ignored.sock", 5)
    assert resp["ok"] is True
    assert resp["pid"] > 0
    assert isinstance(resp["handle"], str) and resp["handle"]
    assert 5 in server_block._children
    assert server_block._children[5].pid == resp["pid"]


def test_terminate_kills_live_child(server_block):
    resp = server_block.spawn("/tmp/ignored.sock", 5)
    pid, handle = resp["pid"], resp["handle"]
    assert _alive(pid)

    out = server_block.terminate(5, handle)
    assert out["ok"] is True
    assert out["status"] == "killed"
    assert 5 not in server_block._children
    assert not _alive(pid)


def test_terminate_stale_handle_does_not_kill_new_generation(server_block):
    r1 = server_block.spawn("/tmp/ignored.sock", 5)
    server_block.terminate(5, r1["handle"])

    r2 = server_block.spawn("/tmp/ignored.sock", 5)
    assert _alive(r2["pid"])

    out = server_block.terminate(5, r1["handle"])
    assert out["ok"] is True
    assert out["status"] == "exited"
    assert _alive(r2["pid"])
    assert server_block._children[5].handle == r2["handle"]


def test_respawn_same_worker_id_kills_superseded_live_child(server_block):
    r1 = server_block.spawn("/tmp/ignored.sock", 5)
    assert _alive(r1["pid"])

    r2 = server_block.spawn("/tmp/ignored.sock", 5)
    try:
        assert r2["ok"] is True
        assert not _alive(r1["pid"])
        assert _alive(r2["pid"])
        assert server_block._children[5].pid == r2["pid"]
        assert server_block._children[5].handle == r2["handle"]
    finally:
        for pid in (r1["pid"], r2["pid"]):
            try:
                os.kill(pid, signal.SIGKILL)
            except ProcessLookupError:
                continue
            with suppress(ChildProcessError):
                os.waitpid(pid, 0)
        server_block._children.clear()


def test_terminate_after_self_exit_is_idempotent():
    srv = _ForkServer(_exit_now)
    try:
        r = srv.spawn("/tmp/ignored.sock", 9)
        deadline = time.monotonic() + 5
        while 9 in srv._children and time.monotonic() < deadline:
            srv.reap()
            time.sleep(0.01)
        assert 9 not in srv._children

        out = srv.terminate(9, r["handle"])
        assert out["ok"] is True
        assert out["status"] == "exited"
    finally:
        _drain(srv)


def test_handles_distinguish_generations(server_block):
    r1 = server_block.spawn("/tmp/ignored.sock", 1)
    r2 = server_block.spawn("/tmp/ignored.sock", 2)
    assert r1["handle"] != r2["handle"]


def test_dispatch_unknown_command(server_block):
    out = server_block.dispatch({"cmd": "nope"})
    assert out["ok"] is False


def test_dispatch_spawn_and_terminate_roundtrip(server_block):
    spawned = server_block.dispatch(
        {"cmd": "spawn", "socket": "/tmp/x.sock", "worker_id": 3}
    )
    assert spawned["ok"] is True
    out = server_block.dispatch(
        {"cmd": "terminate", "worker_id": 3, "handle": spawned["handle"]}
    )
    assert out["ok"] is True
    assert out["status"] == "killed"


def test_control_connection_rejects_non_object_request(server_block):
    server_conn, client_conn = socket.socketpair()
    try:
        client_conn.sendall(b"123\n")
        client_conn.shutdown(socket.SHUT_WR)

        _serve_control_conn(server_block, server_conn, server_conn)

        response = json.loads(client_conn.makefile().readline())
        assert response == {"ok": False, "error": "request must be an object"}
    finally:
        client_conn.close()


def test_control_connection_tolerates_response_disconnect(server_block):
    class DisconnectingConnection:
        def __init__(self) -> None:
            self.read = False

        def recv(self, _size: int) -> bytes:
            if self.read:
                return b""
            self.read = True
            return b'{"cmd":"unknown"}\n'

        def sendall(self, _payload: bytes) -> None:
            raise BrokenPipeError

        def close(self) -> None:
            pass

    _serve_control_conn(
        server_block, DisconnectingConnection(), DisconnectingConnection()
    )
