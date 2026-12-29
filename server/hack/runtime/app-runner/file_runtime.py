from __future__ import annotations

import base64
import binascii
import json
import logging
import mimetypes
import os
import threading
import time
from collections.abc import Mapping
from dataclasses import dataclass, field
from typing import Any
from urllib.parse import parse_qs, urlsplit

import httpx
from graphon.file import File, FileTransferMethod, FileType
from graphon.file.file_factory import standardize_file_type
from graphon.file.file_manager import file_manager
from graphon.nodes.llm.file_saver import FileSaverImpl

logger = logging.getLogger(__name__)

DIFY_FILE_API_BASE_URL_ENV = "APPRUNNER_DIFY_FILE_API_BASE_URL"

_RESOLVE_PATH = "/files/appdeploy/resolve"
_PRODUCED_PATH = "/files/appdeploy/produced"
_REQUEST_TIMEOUT_SECONDS = 30.0
_URL_EXPIRY_SAFETY_SECONDS = 30.0
_BYTES_PER_MEBIBYTE = 1 << 20

KIND_BY_TRANSFER = {
    FileTransferMethod.LOCAL_FILE: "upload",
    FileTransferMethod.TOOL_FILE: "tool",
}

TRANSFER_BY_KIND = {kind: transfer for transfer, kind in KIND_BY_TRANSFER.items()}


class FileGrantError(Exception):
    def __init__(self, message: str, *, code: str) -> None:
        super().__init__(message)
        self.code = code


def _grant_unavailable(reason: str | None) -> FileGrantError:
    if reason:
        return FileGrantError(reason, code="grant_missing")
    return FileGrantError("this run carries no file grant", code="grant_missing")


@dataclass(frozen=True, slots=True)
class ResolvedRunFile:
    id: str
    kind: str
    name: str
    size: int
    extension: str
    mime_type: str
    url: str = ""
    internal_url: str = ""


@dataclass(frozen=True, slots=True)
class ProducedRunFile:
    id: str
    name: str
    size: int
    mime_type: str
    url: str
    internal_url: str
    # FileSaverImpl reads file_key as the storage key; produced files have none.
    file_key: str = ""


def _error_code_for_status(status_code: int) -> str:
    return {
        400: "invalid_request",
        401: "grant_invalid",
        403: "grant_scope_denied",
        404: "file_not_found",
        413: "file_too_large",
    }.get(status_code, "unavailable")


_internal_client: httpx.Client | None = None


def internal_http_client() -> httpx.Client:
    """The shared client for Dify's own file api. trust_env stays off so an
    HTTP_PROXY in the pod's environment cannot capture a call the runner makes
    to a cluster-internal address."""
    global _internal_client
    if _internal_client is None:
        _internal_client = httpx.Client(
            timeout=_REQUEST_TIMEOUT_SECONDS, trust_env=False
        )
    return _internal_client


class FileGrantClient:
    def __init__(
        self,
        base_url: str,
        grant: str,
        *,
        http_client: httpx.Client | None = None,
    ) -> None:
        self._base_url = base_url.rstrip("/")
        self._grant = grant
        self._client = http_client or internal_http_client()

    def _post(self, path: str, **kwargs: Any) -> httpx.Response:
        try:
            return self._client.post(
                self._base_url + path,
                headers={"Authorization": "Bearer " + self._grant},
                **kwargs,
            )
        except httpx.HTTPError as error:
            raise FileGrantError(
                f"dify file api is unreachable: {type(error).__name__}",
                code="unavailable",
            ) from error

    def resolve(
        self, refs: list[tuple[str, str]]
    ) -> dict[tuple[str, str], ResolvedRunFile]:
        response = self._post(
            _RESOLVE_PATH,
            json={"files": [{"id": file_id, "kind": kind} for file_id, kind in refs]},
        )
        if response.status_code != 200:
            raise FileGrantError(
                f"file resolve failed with status {response.status_code}",
                code=_error_code_for_status(response.status_code),
            )
        resolved: dict[tuple[str, str], ResolvedRunFile] = {}
        for item in response.json().get("files") or []:
            if not isinstance(item, Mapping):
                continue
            file_id = str(item.get("id", ""))
            if not item.get("ok"):
                raise FileGrantError(
                    f"file {file_id} is not resolvable: {item.get('error', 'unknown')}",
                    code=str(item.get("error") or "file_not_found"),
                )
            kind = str(item.get("kind", ""))
            resolved[(file_id, kind)] = ResolvedRunFile(
                id=file_id,
                kind=kind,
                name=str(item.get("name", "")),
                size=int(item.get("size", -1)),
                extension=_dot_extension(str(item.get("extension", ""))),
                mime_type=str(item.get("mime_type", "")),
                url=str(item.get("url", "")),
                internal_url=str(item.get("internal_url", "")),
            )
        return resolved

    def produce(
        self,
        *,
        file_binary: bytes,
        mimetype: str,
        filename: str | None = None,
    ) -> ProducedRunFile:
        name = filename or "produced" + (mimetypes.guess_extension(mimetype) or ".bin")
        response = self._post(
            _PRODUCED_PATH,
            files={"file": (name, file_binary, mimetype)},
        )
        if response.status_code != 201:
            raise FileGrantError(
                f"file produce failed with status {response.status_code}",
                code=_error_code_for_status(response.status_code),
            )
        item = response.json()
        return ProducedRunFile(
            id=str(item.get("id", "")),
            name=str(item.get("name", "")) or name,
            size=int(item.get("size", len(file_binary))),
            mime_type=str(item.get("mime_type", "")) or mimetype,
            url=str(item.get("url", "")),
            internal_url=str(item.get("internal_url", "")),
        )


def _signed_url_deadline(url: str, now: float) -> float:
    exp = _token_expiry(url)
    if exp is None:
        return now
    return exp - _URL_EXPIRY_SAFETY_SECONDS


def _token_expiry(url: str) -> float | None:
    tokens = parse_qs(urlsplit(url).query).get("token")
    if not tokens:
        return None
    segments = tokens[0].split(".")
    if len(segments) != 3:
        return None
    payload = segments[1]
    try:
        decoded = base64.urlsafe_b64decode(payload + "=" * (-len(payload) % 4))
        exp = json.loads(decoded).get("exp")
    except (binascii.Error, ValueError):
        return None
    return float(exp) if isinstance(exp, (int, float)) else None


@dataclass(slots=True)
class _CachedURLs:
    url: str
    internal_url: str
    fresh_until: float


class OnDemandFileResolver:
    """Exchanges the run grant for signed URLs at the moment of use, keeping
    each pair only while its own token is comfortably alive."""

    def __init__(
        self,
        client: FileGrantClient,
        *,
        metadata: dict[tuple[str, str], ResolvedRunFile] | None = None,
        clock: Any = time.time,
    ) -> None:
        self._client = client
        self._metadata = dict(metadata or {})
        self._clock = clock
        self._urls: dict[tuple[str, str], _CachedURLs] = {}
        self._lock = threading.Lock()

    def urls(self, file_id: str, kind: str) -> tuple[str, str]:
        key = (file_id, kind)
        now = self._clock()
        with self._lock:
            cached = self._urls.get(key)
            if cached is not None and now < cached.fresh_until:
                return cached.url, cached.internal_url
        resolved = self._client.resolve([key]).get(key)
        if resolved is None:
            raise FileGrantError(
                f"file {file_id} is missing from the resolve response",
                code="file_not_found",
            )
        self._remember(resolved, now=now)
        return resolved.url, resolved.internal_url

    def metadata(self, file_id: str, kind: str) -> ResolvedRunFile:
        key = (file_id, kind)
        with self._lock:
            known = self._metadata.get(key)
        if known is not None:
            return known
        resolved = self._client.resolve([key]).get(key)
        if resolved is None:
            raise FileGrantError(
                f"file {file_id} is missing from the resolve response",
                code="file_not_found",
            )
        self._remember(resolved, now=self._clock())
        return resolved

    def peek_metadata(self, file_id: str, kind: str) -> ResolvedRunFile | None:
        with self._lock:
            return self._metadata.get((file_id, kind))

    def _remember(self, resolved: ResolvedRunFile, *, now: float) -> None:
        key = (resolved.id, resolved.kind)
        with self._lock:
            self._metadata[key] = resolved
            if resolved.internal_url:
                self._urls[key] = _CachedURLs(
                    url=resolved.url,
                    internal_url=resolved.internal_url,
                    fresh_until=min(
                        _signed_url_deadline(resolved.url, now),
                        _signed_url_deadline(resolved.internal_url, now),
                    ),
                )

    def remember_produced(self, produced: ProducedRunFile) -> None:
        self._remember(
            ResolvedRunFile(
                id=produced.id,
                kind="tool",
                name=produced.name,
                size=produced.size,
                extension=_dot_extension(os.path.splitext(produced.name)[1]),
                mime_type=produced.mime_type,
                url=produced.url,
                internal_url=produced.internal_url,
            ),
            now=self._clock(),
        )


class ProducedFileUploader:
    """ToolFileManagerProtocol over the produced endpoint with the run-level
    output budget: every producer in the run shares one counter."""

    def __init__(
        self,
        client: FileGrantClient | None,
        resolver: OnDemandFileResolver | None,
        *,
        max_output_files: int,
        unavailable_reason: str | None = None,
    ) -> None:
        self._client = client
        self._resolver = resolver
        self._max_output_files = max_output_files
        self._unavailable_reason = unavailable_reason
        self._lock = threading.Lock()
        self._produced = 0

    def create_file_by_raw(
        self,
        *,
        file_binary: bytes,
        mimetype: str,
        filename: str | None = None,
    ) -> ProducedRunFile:
        if self._client is None or self._resolver is None:
            raise _grant_unavailable(self._unavailable_reason)
        with self._lock:
            if self._produced >= self._max_output_files:
                raise FileGrantError(
                    f"run produced more than {self._max_output_files} files",
                    code="too_many_output_files",
                )
            self._produced += 1
        try:
            produced = self._client.produce(
                file_binary=file_binary, mimetype=mimetype, filename=filename
            )
        except BaseException:
            with self._lock:
                self._produced -= 1
            raise
        self._resolver.remember_produced(produced)
        return produced

    def get_file_generator_by_tool_file_id(
        self, tool_file_id: str
    ) -> tuple[None, File | None]:
        if self._resolver is None:
            return None, None
        try:
            meta = self._resolver.metadata(tool_file_id, "tool")
        except FileGrantError:
            return None, None
        return None, _file_from_metadata(meta, FileTransferMethod.TOOL_FILE)


def _dot_extension(extension: str) -> str:
    if not extension or extension.startswith("."):
        return extension
    return "." + extension


# graphon refuses to build prompt content out of a file with no extension, so
# Dify's factories never leave one empty: they fall back to the name, then to
# the mime type, then to .bin.
def _resolved_extension(extension: str, filename: str, mime_type: str) -> str:
    candidates = (
        _dot_extension(extension),
        os.path.splitext(filename)[1].lower(),
        (mimetypes.guess_extension(mime_type) or "") if mime_type else "",
    )
    for candidate in candidates:
        if candidate:
            return candidate
    return ".bin"


def _file_type(raw: Any, extension: str, mime_type: str) -> FileType:
    if isinstance(raw, FileType):
        return raw
    if isinstance(raw, str) and raw:
        return FileType(raw)
    return standardize_file_type(extension=extension, mime_type=mime_type)


def _file_from_metadata(
    meta: ResolvedRunFile,
    transfer_method: FileTransferMethod,
    *,
    overrides: Mapping[str, Any] | None = None,
) -> File:
    overrides = overrides or {}
    mime_type = str(overrides.get("mime_type") or meta.mime_type)
    filename = str(overrides.get("filename") or meta.name)
    extension = _resolved_extension(
        str(overrides.get("extension") or meta.extension), filename, mime_type
    )
    return File(
        file_id=meta.id,
        file_type=_file_type(overrides.get("type"), extension, mime_type),
        transfer_method=transfer_method,
        reference=meta.id,
        filename=filename or None,
        extension=extension,
        mime_type=mime_type or None,
        size=int(overrides.get("size") or meta.size),
    )


class RunFileReferenceFactory:
    """FileReferenceFactoryProtocol for both dify-shaped input descriptors and
    the tool_file mappings graphon nodes build for produced files."""

    def __init__(
        self,
        resolver: OnDemandFileResolver | None,
        *,
        unavailable_reason: str | None = None,
    ) -> None:
        self._resolver = resolver
        self._unavailable_reason = unavailable_reason

    def build_from_mapping(self, *, mapping: Mapping[str, Any]) -> File:
        transfer = FileTransferMethod(str(mapping.get("transfer_method", "")))
        if transfer == FileTransferMethod.REMOTE_URL:
            url = str(mapping.get("url") or mapping.get("remote_url") or "")
            if url:
                return self._remote_url_file(mapping, url)
            return self._granted_file(
                mapping,
                FileTransferMethod.LOCAL_FILE,
                self._record_id(mapping, "upload_file_id"),
            )
        if transfer == FileTransferMethod.LOCAL_FILE:
            return self._granted_file(
                mapping,
                FileTransferMethod.LOCAL_FILE,
                self._record_id(mapping, "upload_file_id"),
            )
        if transfer == FileTransferMethod.TOOL_FILE:
            return self._granted_file(
                mapping,
                FileTransferMethod.TOOL_FILE,
                self._record_id(mapping, "tool_file_id"),
            )
        raise ValueError(f"unsupported file transfer_method: {transfer}")

    @staticmethod
    def _record_id(mapping: Mapping[str, Any], key: str) -> str:
        record_id = str(
            mapping.get(key) or mapping.get("related_id") or mapping.get("id") or ""
        )
        if not record_id:
            raise ValueError(f"file descriptor is missing {key}")
        return record_id

    @staticmethod
    def _remote_url_file(mapping: Mapping[str, Any], url: str) -> File:
        mime_type = str(
            mapping.get("mime_type")
            or mimetypes.guess_type(url)[0]
            or "application/octet-stream"
        )
        filename = str(mapping.get("filename") or mapping.get("name") or "")
        # Dify names a remote file after the URL path when the descriptor does
        # not, and its extension follows the name.
        extension = _resolved_extension(
            str(mapping.get("extension") or ""),
            filename or urlsplit(url).path,
            mime_type,
        )
        return File(
            file_type=_file_type(mapping.get("type"), extension, mime_type),
            transfer_method=FileTransferMethod.REMOTE_URL,
            remote_url=url,
            filename=filename or None,
            extension=extension,
            mime_type=mime_type,
            size=int(mapping.get("size") or -1),
        )

    def _granted_file(
        self,
        mapping: Mapping[str, Any],
        transfer_method: FileTransferMethod,
        record_id: str,
    ) -> File:
        if self._resolver is None:
            raise _grant_unavailable(self._unavailable_reason)
        meta = self._resolver.metadata(record_id, KIND_BY_TRANSFER[transfer_method])
        return _file_from_metadata(meta, transfer_method, overrides=mapping)


def _looks_like_file(value: Any) -> bool:
    return isinstance(value, Mapping) and "transfer_method" in value


def _is_usable_file(value: Any) -> bool:
    if not isinstance(value, Mapping) or not value.get("transfer_method"):
        return False
    if str(value["transfer_method"]) != FileTransferMethod.REMOTE_URL.value:
        return True
    return bool(value.get("url") or value.get("remote_url"))


# One stray entry in a file list makes graphon type the whole list as array[any],
# and every node that reads files then sees none of them. Dify drops the strays
# instead, which is why this discards rather than raises.
def _only_files(values: list[Any]) -> list[Any]:
    if not any(_looks_like_file(item) for item in values):
        return values
    kept = [item for item in values if _is_usable_file(item)]
    if len(kept) != len(values):
        logger.warning(
            "dropped %d entries that are not files from a file list",
            len(values) - len(kept),
        )
    return kept


@dataclass(slots=True)
class RunFileServices:
    workflow_runtime: Any
    reference_factory: RunFileReferenceFactory
    tool_file_manager: ProducedFileUploader
    llm_file_saver: FileSaverImpl
    http_file_manager: Any = field(default=file_manager)
    max_tool_blob_bytes: int | None = None

    def materialize(self, value: Any) -> Any:
        if isinstance(value, list):
            return [self.materialize(item) for item in _only_files(value)]
        if isinstance(value, tuple):
            return tuple(self.materialize(item) for item in value)
        if not isinstance(value, Mapping):
            return value
        if "transfer_method" not in value:
            return {key: self.materialize(item) for key, item in value.items()}
        return self.reference_factory.build_from_mapping(mapping=value)


def build_run_file_services(
    file_context: Mapping[str, Any] | None,
    *,
    base_url: str | None = None,
    http_client: httpx.Client | None = None,
    clock: Any = time.time,
) -> RunFileServices:
    from workflow_file_runtime import AppRunnerWorkflowFileRuntime

    if base_url is None:
        base_url = os.environ.get(DIFY_FILE_API_BASE_URL_ENV, "").strip()

    context = file_context or {}
    grant = str(context.get("grant") or "")
    reason = None
    if not file_context or not grant:
        reason = "this run carries no file grant"
    if grant and not base_url:
        grant = ""
        reason = f"{DIFY_FILE_API_BASE_URL_ENV} is not configured"

    client: FileGrantClient | None = None
    resolver: OnDemandFileResolver | None = None
    max_blob_bytes: int | None = None
    if grant:
        client = FileGrantClient(base_url, grant, http_client=http_client)
        resolver = OnDemandFileResolver(
            client, metadata=_context_metadata(context), clock=clock
        )
        limits = context.get("limits") or {}
        file_size_limit = int(limits.get("file_size_limit") or 0)
        if file_size_limit > 0:
            max_blob_bytes = file_size_limit * _BYTES_PER_MEBIBYTE

    uploader = ProducedFileUploader(
        client,
        resolver,
        max_output_files=int(
            (context.get("produce_limits") or {}).get("max_output_files") or 0
        ),
        unavailable_reason=reason,
    )
    factory = RunFileReferenceFactory(resolver, unavailable_reason=reason)
    return RunFileServices(
        workflow_runtime=AppRunnerWorkflowFileRuntime(
            resolver, unavailable_reason=reason
        ),
        reference_factory=factory,
        tool_file_manager=uploader,
        llm_file_saver=FileSaverImpl(
            tool_file_manager=uploader, file_reference_factory=factory
        ),
        max_tool_blob_bytes=max_blob_bytes,
    )


def _context_metadata(
    context: Mapping[str, Any],
) -> dict[tuple[str, str], ResolvedRunFile]:
    metadata: dict[tuple[str, str], ResolvedRunFile] = {}
    for item in context.get("files") or []:
        if not isinstance(item, Mapping):
            continue
        file_id = str(item.get("id", ""))
        kind = str(item.get("kind", ""))
        if not file_id or not kind:
            continue
        metadata[(file_id, kind)] = ResolvedRunFile(
            id=file_id,
            kind=kind,
            name=str(item.get("name", "")),
            size=int(item.get("size", -1)),
            extension=_dot_extension(str(item.get("extension", ""))),
            mime_type=str(item.get("mime_type", "")),
        )
    return metadata
