from __future__ import annotations

import os
from collections.abc import Generator
from typing import Literal, Protocol, override

from graphon.file import File, FileTransferMethod
from graphon.file.protocols import WorkflowFileRuntimeProtocol
from graphon.http.protocols import HttpResponseProtocol

from file_runtime import KIND_BY_TRANSFER, FileGrantError, internal_http_client
from ssrf_proxy import outbound_http_client

MULTIMODAL_SEND_FORMAT_ENV = "MULTIMODAL_SEND_FORMAT"

_MULTIMODAL_SEND_FORMATS = ("base64", "url")
_DEFAULT_MULTIMODAL_SEND_FORMAT = "base64"


class FileURLResolver(Protocol):
    def urls(self, file_id: str, kind: str) -> tuple[str, str]: ...


class AppRunnerWorkflowFileRuntime(WorkflowFileRuntimeProtocol):
    """Signed-on-use file runtime: grant-backed files carry only their record
    id, and every URL or byte read exchanges the run grant for a fresh
    signature at that moment."""

    def __init__(
        self,
        resolver: FileURLResolver | None = None,
        *,
        unavailable_reason: str | None = None,
    ) -> None:
        self._resolver = resolver
        self._unavailable_reason = unavailable_reason

    @property
    @override
    def multimodal_send_format(self) -> str:
        value = os.environ.get(MULTIMODAL_SEND_FORMAT_ENV, "").strip()
        if not value:
            return _DEFAULT_MULTIMODAL_SEND_FORMAT
        if value not in _MULTIMODAL_SEND_FORMATS:
            raise ValueError(
                f"{MULTIMODAL_SEND_FORMAT_ENV} must be one of "
                f"{_MULTIMODAL_SEND_FORMATS}, got {value!r}"
            )
        return value

    @override
    def http_get(
        self, url: str, *, follow_redirects: bool = True
    ) -> HttpResponseProtocol:
        # Only remote_url files reach here, and their URL came from the caller.
        return outbound_http_client().get(url, follow_redirects=follow_redirects)

    @override
    def storage_load(self, path: str, *, stream: bool = False) -> bytes | Generator:
        raise NotImplementedError("app-runner does not support storage file loading")

    @override
    def load_file_bytes(self, *, file: File) -> bytes:
        if file.transfer_method == FileTransferMethod.REMOTE_URL:
            if not file.remote_url:
                raise ValueError("Missing file remote_url")
            response = self.http_get(file.remote_url)
        else:
            # A signed url addresses Dify's file api, which the ssrf proxy is
            # configured to refuse; this chain is the runner's own.
            _, url = self._signed_urls(file)
            response = internal_http_client().get(url, follow_redirects=True)
        response.raise_for_status()
        return response.content

    @override
    def resolve_file_url(self, *, file: File, for_external: bool = True) -> str | None:
        if file.transfer_method == FileTransferMethod.REMOTE_URL:
            return file.remote_url
        url, internal_url = self._signed_urls(file)
        return url if for_external else internal_url

    @override
    def resolve_upload_file_url(
        self,
        *,
        upload_file_id: str,
        as_attachment: bool = False,
        for_external: bool = True,
    ) -> str:
        url, internal_url = self._resolve(upload_file_id, "upload")
        return url if for_external else internal_url

    @override
    def resolve_tool_file_url(
        self,
        *,
        tool_file_id: str,
        extension: str,
        for_external: bool = True,
    ) -> str:
        url, internal_url = self._resolve(tool_file_id, "tool")
        return url if for_external else internal_url

    @override
    def verify_preview_signature(
        self,
        *,
        preview_kind: Literal["image", "file"],
        file_id: str,
        timestamp: str,
        nonce: str,
        sign: str,
    ) -> bool:
        raise NotImplementedError("app-runner does not support file preview signatures")

    def _signed_urls(self, file: File) -> tuple[str, str]:
        kind = KIND_BY_TRANSFER.get(file.transfer_method)
        if kind is None:
            raise NotImplementedError(
                f"app-runner does not support {file.transfer_method} files"
            )
        record_id = file.related_id
        if not record_id:
            raise ValueError("Missing file reference")
        return self._resolve(record_id, kind)

    def _resolve(self, record_id: str, kind: str) -> tuple[str, str]:
        if self._resolver is None:
            reason = self._unavailable_reason or "this run carries no file grant"
            raise FileGrantError(reason, code="grant_missing")
        return self._resolver.urls(record_id, kind)
