from __future__ import annotations

import pytest
from graphon.file import File, FileTransferMethod, FileType

from file_runtime import FileGrantError
from workflow_file_runtime import (
    MULTIMODAL_SEND_FORMAT_ENV,
    AppRunnerWorkflowFileRuntime,
)


class _StubResolver:
    def __init__(self) -> None:
        self.calls: list[tuple[str, str]] = []

    def urls(self, file_id: str, kind: str) -> tuple[str, str]:
        self.calls.append((file_id, kind))
        return (
            f"https://external.example/{kind}/{file_id}?token=t",
            f"http://internal.example/{kind}/{file_id}?token=t",
        )


def remote_file() -> File:
    return File(
        file_type=FileType.IMAGE,
        transfer_method=FileTransferMethod.REMOTE_URL,
        remote_url="https://user.example/cat.png",
        filename="cat.png",
        extension=".png",
        mime_type="image/png",
    )


def granted_file(transfer_method: FileTransferMethod) -> File:
    return File(
        file_type=FileType.DOCUMENT,
        transfer_method=transfer_method,
        reference="11111111-1111-4111-8111-111111111111",
        filename="doc.pdf",
        extension=".pdf",
        mime_type="application/pdf",
    )


def test_remote_url_files_keep_their_own_url() -> None:
    runtime = AppRunnerWorkflowFileRuntime()
    file = remote_file()

    assert runtime.resolve_file_url(file=file) == "https://user.example/cat.png"
    assert (
        runtime.resolve_file_url(file=file, for_external=False)
        == "https://user.example/cat.png"
    )


def test_granted_files_sign_on_every_use() -> None:
    resolver = _StubResolver()
    runtime = AppRunnerWorkflowFileRuntime(resolver)
    file = granted_file(FileTransferMethod.LOCAL_FILE)

    external = runtime.resolve_file_url(file=file)
    internal = runtime.resolve_file_url(file=file, for_external=False)

    assert external == (
        "https://external.example/upload/11111111-1111-4111-8111-111111111111?token=t"
    )
    assert internal == (
        "http://internal.example/upload/11111111-1111-4111-8111-111111111111?token=t"
    )
    assert resolver.calls == [("11111111-1111-4111-8111-111111111111", "upload")] * 2

    tool_file = granted_file(FileTransferMethod.TOOL_FILE)
    assert runtime.resolve_file_url(file=tool_file, for_external=False) == (
        "http://internal.example/tool/11111111-1111-4111-8111-111111111111?token=t"
    )


class _StubResponse:
    content = b"file-bytes"

    def raise_for_status(self) -> None:
        return None


class _StubHttpClient:
    def __init__(self) -> None:
        self.calls: list[tuple[str, bool]] = []

    def get(self, url: str, *, follow_redirects: bool) -> _StubResponse:
        self.calls.append((url, follow_redirects))
        return _StubResponse()


def stub_http_clients(
    monkeypatch: pytest.MonkeyPatch,
) -> tuple[_StubHttpClient, _StubHttpClient]:
    internal, outbound = _StubHttpClient(), _StubHttpClient()
    monkeypatch.setattr("workflow_file_runtime.internal_http_client", lambda: internal)
    monkeypatch.setattr("workflow_file_runtime.outbound_http_client", lambda: outbound)
    return internal, outbound


def test_a_granted_file_is_read_over_the_runners_own_chain(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    internal, outbound = stub_http_clients(monkeypatch)
    runtime = AppRunnerWorkflowFileRuntime(_StubResolver())

    data = runtime.load_file_bytes(file=granted_file(FileTransferMethod.LOCAL_FILE))

    assert data == b"file-bytes"
    assert internal.calls == [
        (
            "http://internal.example/upload/11111111-1111-4111-8111-111111111111?token=t",
            True,
        )
    ]
    assert outbound.calls == []


def test_a_remote_url_file_is_read_through_the_ssrf_proxy(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    internal, outbound = stub_http_clients(monkeypatch)
    runtime = AppRunnerWorkflowFileRuntime(_StubResolver())

    assert runtime.load_file_bytes(file=remote_file()) == b"file-bytes"
    assert runtime.http_get("https://user.example/cat.png").content == b"file-bytes"

    assert outbound.calls == [("https://user.example/cat.png", True)] * 2
    assert internal.calls == []


def test_grantless_runtime_refuses_granted_files_with_the_reason() -> None:
    runtime = AppRunnerWorkflowFileRuntime(
        None, unavailable_reason="file grant is unavailable"
    )

    with pytest.raises(FileGrantError, match="unavailable") as excinfo:
        runtime.resolve_file_url(file=granted_file(FileTransferMethod.LOCAL_FILE))
    assert excinfo.value.code == "grant_missing"

    with pytest.raises(FileGrantError, match="no file grant"):
        AppRunnerWorkflowFileRuntime().resolve_upload_file_url(upload_file_id="f")


def test_multimodal_content_travels_as_base64_by_default(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.delenv(MULTIMODAL_SEND_FORMAT_ENV, raising=False)

    assert AppRunnerWorkflowFileRuntime().multimodal_send_format == "base64"


def test_multimodal_send_format_follows_difys_environment(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setenv(MULTIMODAL_SEND_FORMAT_ENV, "url")

    assert AppRunnerWorkflowFileRuntime().multimodal_send_format == "url"


def test_multimodal_send_format_rejects_a_format_dify_does_not_know(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setenv(MULTIMODAL_SEND_FORMAT_ENV, "datauri")

    with pytest.raises(ValueError, match=MULTIMODAL_SEND_FORMAT_ENV):
        _ = AppRunnerWorkflowFileRuntime().multimodal_send_format


def test_runtime_rejects_unsupported_file_capabilities() -> None:
    runtime = AppRunnerWorkflowFileRuntime(_StubResolver())

    with pytest.raises(NotImplementedError, match="storage file loading"):
        runtime.storage_load("storage-key")
    with pytest.raises(NotImplementedError, match="preview signatures"):
        runtime.verify_preview_signature(
            preview_kind="image",
            file_id="file-1",
            timestamp="1",
            nonce="nonce",
            sign="signature",
        )
    datasource = File(
        file_type=FileType.IMAGE,
        transfer_method=FileTransferMethod.DATASOURCE_FILE,
        reference="datasource-file",
    )
    with pytest.raises(NotImplementedError, match="datasource_file"):
        runtime.resolve_file_url(file=datasource)
