from __future__ import annotations

import base64
import json
import threading
from typing import Any

import httpx
import pytest
from graphon.file import File, FileTransferMethod, FileType

from file_runtime import (
    FileGrantClient,
    FileGrantError,
    OnDemandFileResolver,
    ProducedFileUploader,
    ProducedRunFile,
    ResolvedRunFile,
    RunFileReferenceFactory,
    build_run_file_services,
)

UPLOAD_ID = "11111111-1111-4111-8111-111111111111"
TOOL_ID = "22222222-2222-4222-8222-222222222222"


def signed_url(base: str, exp: float) -> str:
    payload = (
        base64.urlsafe_b64encode(json.dumps({"exp": exp}).encode()).decode().rstrip("=")
    )
    return f"{base}?token=h.{payload}.s"


def resolved_item(file_id: str, kind: str, exp: float = 10_000.0) -> dict[str, Any]:
    return {
        "id": file_id,
        "ok": True,
        "kind": kind,
        "name": "doc.pdf",
        "size": 3,
        "extension": "pdf",
        "mime_type": "application/pdf",
        "url": signed_url(f"https://external.example/{file_id}", exp),
        "internal_url": signed_url(f"http://internal.example/{file_id}", exp),
    }


class GrantAPI:
    def __init__(self) -> None:
        self.resolve_requests: list[dict[str, Any]] = []
        self.produce_requests: list[dict[str, Any]] = []
        self.resolve_response: Any = None
        self.resolve_status = 200
        self.produce_status = 201
        self.url_exp = 10_000.0
        self.auth_headers: list[str] = []

    def client(self, grant: str = "grant-token") -> FileGrantClient:
        return FileGrantClient(
            "http://dify-api.example",
            grant,
            http_client=httpx.Client(transport=httpx.MockTransport(self._handle)),
        )

    def _handle(self, request: httpx.Request) -> httpx.Response:
        self.auth_headers.append(request.headers.get("Authorization", ""))
        if request.url.path == "/files/appdeploy/resolve":
            body = json.loads(request.content)
            self.resolve_requests.append(body)
            if self.resolve_status != 200:
                return httpx.Response(self.resolve_status, json={"error": "denied"})
            files = self.resolve_response
            if files is None:
                files = [
                    resolved_item(ref["id"], ref["kind"], self.url_exp)
                    for ref in body["files"]
                ]
            return httpx.Response(200, json={"files": files})
        if request.url.path == "/files/appdeploy/produced":
            self.produce_requests.append(
                {
                    "content_type": request.headers.get("Content-Type", ""),
                    "body": request.content,
                }
            )
            if self.produce_status != 201:
                return httpx.Response(self.produce_status, json={"error": "too large"})
            return httpx.Response(
                201,
                json={
                    "id": TOOL_ID,
                    "name": "produced.png",
                    "size": 3,
                    "mime_type": "image/png",
                    "url": signed_url(
                        f"https://external.example/{TOOL_ID}", self.url_exp
                    ),
                    "internal_url": signed_url(
                        f"http://internal.example/{TOOL_ID}", self.url_exp
                    ),
                },
            )
        raise AssertionError(f"unexpected path {request.url.path}")


def test_grant_client_resolves_files_with_the_bearer_grant() -> None:
    api = GrantAPI()
    resolved = api.client().resolve([(UPLOAD_ID, "upload"), (TOOL_ID, "tool")])

    assert api.auth_headers == ["Bearer grant-token"]
    assert api.resolve_requests == [
        {
            "files": [
                {"id": UPLOAD_ID, "kind": "upload"},
                {"id": TOOL_ID, "kind": "tool"},
            ],
        }
    ]
    upload = resolved[(UPLOAD_ID, "upload")]
    assert upload.name == "doc.pdf"
    assert upload.extension == ".pdf"
    assert upload.internal_url.startswith(f"http://internal.example/{UPLOAD_ID}")


def test_grant_client_raises_per_item_resolve_failures() -> None:
    api = GrantAPI()
    api.resolve_response = [{"id": UPLOAD_ID, "ok": False, "error": "file_not_found"}]

    with pytest.raises(FileGrantError) as excinfo:
        api.client().resolve([(UPLOAD_ID, "upload")])
    assert excinfo.value.code == "file_not_found"


@pytest.mark.parametrize(
    ("status", "code"),
    [(401, "grant_invalid"), (403, "grant_scope_denied"), (400, "invalid_request")],
)
def test_grant_client_classifies_resolve_statuses(status: int, code: str) -> None:
    api = GrantAPI()
    api.resolve_status = status

    with pytest.raises(FileGrantError) as excinfo:
        api.client().resolve([(UPLOAD_ID, "upload")])
    assert excinfo.value.code == code
    assert "grant-token" not in str(excinfo.value)


def test_grant_client_produces_multipart_files() -> None:
    api = GrantAPI()
    produced = api.client().produce(
        file_binary=b"png", mimetype="image/png", filename="chart.png"
    )

    assert produced.id == TOOL_ID
    assert produced.mime_type == "image/png"
    request = api.produce_requests[0]
    assert request["content_type"].startswith("multipart/form-data")
    assert b'name="file"' in request["body"]
    assert b"chart.png" in request["body"]
    assert b"png" in request["body"]


def test_grant_client_maps_produce_overflow_to_file_too_large() -> None:
    api = GrantAPI()
    api.produce_status = 413

    with pytest.raises(FileGrantError) as excinfo:
        api.client().produce(file_binary=b"x", mimetype="image/png")
    assert excinfo.value.code == "file_too_large"


def test_grant_client_wraps_transport_failures() -> None:
    def refuse(request: httpx.Request) -> httpx.Response:
        raise httpx.ConnectError("boom", request=request)

    client = FileGrantClient(
        "http://dify-api.example",
        "grant-token",
        http_client=httpx.Client(transport=httpx.MockTransport(refuse)),
    )
    with pytest.raises(FileGrantError) as excinfo:
        client.resolve([(UPLOAD_ID, "upload")])
    assert excinfo.value.code == "unavailable"
    assert "grant-token" not in str(excinfo.value)


def test_resolver_keeps_urls_until_the_safety_margin() -> None:
    api = GrantAPI()
    api.url_exp = 1000.0
    now = 0.0
    resolver = OnDemandFileResolver(api.client(), clock=lambda: now)

    first = resolver.urls(UPLOAD_ID, "upload")
    assert resolver.urls(UPLOAD_ID, "upload") == first
    assert len(api.resolve_requests) == 1

    now = 969.0
    assert resolver.urls(UPLOAD_ID, "upload") == first
    assert len(api.resolve_requests) == 1

    now = 971.0
    api.url_exp = 2000.0
    resolver.urls(UPLOAD_ID, "upload")
    assert len(api.resolve_requests) == 2


def test_resolver_answers_metadata_from_the_admission_context() -> None:
    api = GrantAPI()
    known = ResolvedRunFile(
        id=UPLOAD_ID,
        kind="upload",
        name="doc.pdf",
        size=3,
        extension=".pdf",
        mime_type="application/pdf",
    )
    resolver = OnDemandFileResolver(
        api.client(), metadata={(UPLOAD_ID, "upload"): known}
    )

    assert resolver.metadata(UPLOAD_ID, "upload") is known
    assert api.resolve_requests == []

    fetched = resolver.metadata(TOOL_ID, "tool")
    assert fetched.mime_type == "application/pdf"
    assert len(api.resolve_requests) == 1


def test_uploader_shares_one_output_budget_across_producers() -> None:
    api = GrantAPI()
    client = api.client()
    resolver = OnDemandFileResolver(client, clock=lambda: 0.0)
    uploader = ProducedFileUploader(client, resolver, max_output_files=2)

    uploader.create_file_by_raw(file_binary=b"a", mimetype="image/png")
    uploader.create_file_by_raw(file_binary=b"b", mimetype="image/png")
    with pytest.raises(FileGrantError) as excinfo:
        uploader.create_file_by_raw(file_binary=b"c", mimetype="image/png")
    assert excinfo.value.code == "too_many_output_files"
    assert len(api.produce_requests) == 2


def test_uploader_releases_the_slot_when_the_upload_fails() -> None:
    api = GrantAPI()
    client = api.client()
    resolver = OnDemandFileResolver(client, clock=lambda: 0.0)
    uploader = ProducedFileUploader(client, resolver, max_output_files=1)

    api.produce_status = 500
    with pytest.raises(FileGrantError):
        uploader.create_file_by_raw(file_binary=b"a", mimetype="image/png")

    api.produce_status = 201
    produced = uploader.create_file_by_raw(file_binary=b"a", mimetype="image/png")
    assert produced.id == TOOL_ID


def test_uploader_counts_concurrent_producers_exactly() -> None:
    api = GrantAPI()
    client = api.client()
    resolver = OnDemandFileResolver(client, clock=lambda: 0.0)
    uploader = ProducedFileUploader(client, resolver, max_output_files=8)
    failures: list[FileGrantError] = []
    lock = threading.Lock()

    def produce() -> None:
        try:
            uploader.create_file_by_raw(file_binary=b"a", mimetype="image/png")
        except FileGrantError as error:
            with lock:
                failures.append(error)

    threads = [threading.Thread(target=produce) for _ in range(16)]
    for thread in threads:
        thread.start()
    for thread in threads:
        thread.join()

    assert len(api.produce_requests) == 8
    assert len(failures) == 8


def test_uploader_without_grant_uses_the_unavailable_reason() -> None:
    uploader = ProducedFileUploader(
        None,
        None,
        max_output_files=0,
        unavailable_reason="file grant is unavailable",
    )
    with pytest.raises(FileGrantError, match="unavailable"):
        uploader.create_file_by_raw(file_binary=b"a", mimetype="image/png")


def test_uploader_resolves_tool_files_it_produced_without_network() -> None:
    api = GrantAPI()
    client = api.client()
    resolver = OnDemandFileResolver(client, clock=lambda: 0.0)
    uploader = ProducedFileUploader(client, resolver, max_output_files=5)

    produced = uploader.create_file_by_raw(file_binary=b"png", mimetype="image/png")
    _, file = uploader.get_file_generator_by_tool_file_id(produced.id)

    assert isinstance(file, File)
    assert file.transfer_method == FileTransferMethod.TOOL_FILE
    assert file.related_id == TOOL_ID
    assert file.mime_type == "image/png"
    assert api.resolve_requests == []


def test_factory_builds_granted_and_direct_files() -> None:
    api = GrantAPI()
    known = ResolvedRunFile(
        id=UPLOAD_ID,
        kind="upload",
        name="doc.pdf",
        size=3,
        extension=".pdf",
        mime_type="application/pdf",
    )
    resolver = OnDemandFileResolver(
        api.client(), metadata={(UPLOAD_ID, "upload"): known}
    )
    factory = RunFileReferenceFactory(resolver)

    uploaded = factory.build_from_mapping(
        mapping={
            "type": "document",
            "transfer_method": "local_file",
            "upload_file_id": UPLOAD_ID,
        }
    )
    assert uploaded.transfer_method == FileTransferMethod.LOCAL_FILE
    assert uploaded.related_id == UPLOAD_ID
    assert uploaded.filename == "doc.pdf"
    assert uploaded.extension == ".pdf"
    assert uploaded.size == 3
    assert uploaded.type == FileType.DOCUMENT
    assert api.resolve_requests == []

    direct = factory.build_from_mapping(
        mapping={
            "type": "image",
            "transfer_method": "remote_url",
            "url": "https://user.example/cat.png",
        }
    )
    assert direct.transfer_method == FileTransferMethod.REMOTE_URL
    assert direct.remote_url == "https://user.example/cat.png"

    produced_ref = factory.build_from_mapping(
        mapping={
            "tool_file_id": TOOL_ID,
            "transfer_method": FileTransferMethod.TOOL_FILE,
        }
    )
    assert produced_ref.transfer_method == FileTransferMethod.TOOL_FILE
    assert produced_ref.related_id == TOOL_ID
    assert len(api.resolve_requests) == 1


def test_factory_without_grant_refuses_granted_shapes() -> None:
    factory = RunFileReferenceFactory(None)
    with pytest.raises(FileGrantError, match="no file grant"):
        factory.build_from_mapping(
            mapping={
                "type": "document",
                "transfer_method": "local_file",
                "upload_file_id": UPLOAD_ID,
            }
        )


def file_context() -> dict[str, Any]:
    return {
        "grant": "grant-token",
        "expires_at": 4_102_444_800,
        "limits": {"file_size_limit": 15},
        "produce_limits": {"max_output_files": 50},
        "files": [
            {
                "id": UPLOAD_ID,
                "kind": "upload",
                "name": "doc.pdf",
                "size": 3,
                "extension": "pdf",
                "mime_type": "application/pdf",
            }
        ],
    }


def test_services_materialize_run_inputs_into_files() -> None:
    services = build_run_file_services(
        file_context(),
        base_url="http://dify-api.example",
        http_client=httpx.Client(transport=httpx.MockTransport(GrantAPI()._handle)),
    )

    materialized = services.materialize(
        {
            "document": {
                "type": "document",
                "transfer_method": "local_file",
                "upload_file_id": UPLOAD_ID,
            },
            "nested": [
                {
                    "type": "image",
                    "transfer_method": "remote_url",
                    "url": "https://user.example/cat.png",
                }
            ],
            "text": "hello",
        }
    )

    document = materialized["document"]
    assert isinstance(document, File)
    assert document.transfer_method == FileTransferMethod.LOCAL_FILE
    assert document.related_id == UPLOAD_ID
    nested = materialized["nested"][0]
    assert nested.transfer_method == FileTransferMethod.REMOTE_URL
    assert materialized["text"] == "hello"
    assert services.max_tool_blob_bytes == 15 << 20


def test_services_without_context_stay_grantless() -> None:
    services = build_run_file_services(None, base_url="http://dify-api.example")
    with pytest.raises(FileGrantError, match="no file grant"):
        services.reference_factory.build_from_mapping(
            mapping={
                "type": "document",
                "transfer_method": "local_file",
                "upload_file_id": UPLOAD_ID,
            }
        )
    assert services.max_tool_blob_bytes is None


def test_services_refuse_a_grant_without_a_base_url() -> None:
    services = build_run_file_services(file_context(), base_url="")
    with pytest.raises(FileGrantError, match="APPRUNNER_DIFY_FILE_API_BASE_URL"):
        services.workflow_runtime.resolve_upload_file_url(upload_file_id=UPLOAD_ID)


def test_llm_file_saver_uploads_and_rebuilds_the_file() -> None:
    api = GrantAPI()
    services = build_run_file_services(
        file_context(),
        base_url="http://dify-api.example",
        http_client=httpx.Client(transport=httpx.MockTransport(api._handle)),
    )

    file = services.llm_file_saver.save_binary_string(
        b"png-bytes", "image/png", FileType.IMAGE
    )

    assert isinstance(file, File)
    assert file.transfer_method == FileTransferMethod.TOOL_FILE
    assert file.related_id == TOOL_ID
    assert file.type == FileType.IMAGE
    assert len(api.produce_requests) == 1


def test_produced_file_key_is_empty_for_saver_compat() -> None:
    produced = ProducedRunFile(
        id=TOOL_ID,
        name="produced.png",
        size=3,
        mime_type="image/png",
        url="https://external.example/x",
        internal_url="http://internal.example/x",
    )
    assert produced.file_key == ""


MINIMAL_WORKFLOW_DSL = """\
kind: app
app:
  name: file-context-test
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
          outputs: []
    edges:
      - source: start
        target: end
"""


def run_frame(context: dict[str, Any] | None) -> dict[str, Any]:
    data: dict[str, Any] = {
        "task_id": "task-1",
        "workflow_run_id": "run-1",
        "workflow_id": "33333333-3333-4333-8333-333333333333",
        "revision_id": "revision-1",
        "response_mode": "blocking",
        "payload": {"inputs": {}, "files": []},
        "run_secrets": {"secret_env": {}, "template_secret_env": [], "credentials": []},
    }
    if context is not None:
        data["file_context"] = context
    return {"type": "run_task", "request_id": "req-1", "data": data}


def test_run_task_registers_the_grant_backed_runtime(tmp_path, monkeypatch) -> None:
    import socket

    from graphon.file.runtime import get_workflow_file_runtime

    import run_runtime
    from graphon_runner_server import GraphonRunnerServer
    from protocol import recv_frame

    server_sock, peer = socket.socketpair()
    server = GraphonRunnerServer(server_sock)
    server.outbound.start()
    server.pump.start()
    dsl_file = tmp_path / "workflow.yaml"
    dsl_file.write_text(MINIMAL_WORKFLOW_DSL, encoding="utf-8")
    monkeypatch.setenv("APPRUNNER_DIFY_FILE_API_BASE_URL", "http://dify-api.example")
    captured: dict[str, Any] = {}
    try:
        server.load_revision(
            {
                "request_id": "load-1",
                "data": {
                    "revision_id": "revision-1",
                    "dsl_path": str(dsl_file),
                    "load_plan": {
                        "credential_slots": [],
                        "env_vars": [],
                        "secret_env_names": [],
                        "template_secret_env_names": [],
                    },
                },
            }
        )
        assert recv_frame(peer)["data"]["success"] is True

        def build_engine(plan, credentials, environment_variables, **kwargs):
            captured["file_services"] = kwargs["file_services"]
            captured["runtime"] = get_workflow_file_runtime()
            raise RuntimeError("stop before running")

        monkeypatch.setattr(run_runtime, "build_engine", build_engine)
        server.run_task(run_frame(file_context()))

        assert recv_frame(peer)["type"] == "task_error"
        services = captured["file_services"]
        assert services is not None
        assert services.max_tool_blob_bytes == 15 << 20
        assert captured["runtime"] is services.workflow_runtime
        with pytest.raises(FileGrantError, match=r"more than"):
            for _ in range(51):
                services.tool_file_manager._produced = 50
                services.tool_file_manager.create_file_by_raw(
                    file_binary=b"x", mimetype="image/png"
                )

        server.run_task(run_frame(None))
        assert recv_frame(peer)["type"] == "task_error"
        grantless = captured["file_services"]
        with pytest.raises(FileGrantError, match="no file grant"):
            grantless.reference_factory.build_from_mapping(
                mapping={
                    "type": "document",
                    "transfer_method": "local_file",
                    "upload_file_id": UPLOAD_ID,
                }
            )
    finally:
        server.outbound.close()
        server.pump.close()
        peer.close()
        server_sock.close()


def granted_factory(
    *, name: str, extension: str, mime_type: str
) -> RunFileReferenceFactory:
    known = ResolvedRunFile(
        id=UPLOAD_ID,
        kind="upload",
        name=name,
        size=3,
        extension=extension,
        mime_type=mime_type,
    )
    return RunFileReferenceFactory(
        OnDemandFileResolver(
            GrantAPI().client(), metadata={(UPLOAD_ID, "upload"): known}
        )
    )


@pytest.mark.parametrize(
    ("name", "extension", "mime_type", "want"),
    [
        ("doc.pdf", "pdf", "application/pdf", ".pdf"),
        ("doc.pdf", "", "application/octet-stream", ".pdf"),
        ("doc", "", "application/pdf", ".pdf"),
        ("doc", "", "application/x-not-a-real-type", ".bin"),
    ],
)
def test_granted_files_always_carry_an_extension(
    name: str, extension: str, mime_type: str, want: str
) -> None:
    file = granted_factory(
        name=name, extension=extension, mime_type=mime_type
    ).build_from_mapping(
        mapping={"transfer_method": "local_file", "upload_file_id": UPLOAD_ID}
    )

    assert file.extension == want


@pytest.mark.parametrize(
    ("mapping", "want"),
    [
        ({"extension": "csv"}, ".csv"),
        ({"filename": "report.csv"}, ".csv"),
        ({"mime_type": "text/csv"}, ".csv"),
        ({"mime_type": "application/x-not-a-real-type"}, ".bin"),
    ],
)
def test_remote_url_files_always_carry_an_extension(
    mapping: dict[str, Any], want: str
) -> None:
    file = RunFileReferenceFactory(None).build_from_mapping(
        mapping={"transfer_method": "remote_url", "url": "https://user.example/blob"}
        | mapping
    )

    assert file.extension == want


def test_remote_url_extension_falls_back_to_the_url_path() -> None:
    file = RunFileReferenceFactory(None).build_from_mapping(
        mapping={
            "transfer_method": "remote_url",
            "url": "https://user.example/report.csv",
        }
    )

    assert file.extension == ".csv"


@pytest.mark.parametrize(
    ("name", "mime_type", "want"),
    [
        ("report.pdf", "application/octet-stream", FileType.DOCUMENT),
        ("report.csv", "application/octet-stream", FileType.DOCUMENT),
        ("cat.png", "application/octet-stream", FileType.IMAGE),
        ("blob.zzz", "application/octet-stream", FileType.CUSTOM),
        ("blob", "application/pdf", FileType.DOCUMENT),
    ],
)
def test_untyped_files_are_classified_by_extension_before_mime_type(
    name: str, mime_type: str, want: FileType
) -> None:
    file = granted_factory(
        name=name, extension="", mime_type=mime_type
    ).build_from_mapping(
        mapping={"transfer_method": "local_file", "upload_file_id": UPLOAD_ID}
    )

    assert file.type == want


def materialized_files(files: list[Any]) -> list[Any]:
    services = build_run_file_services(
        file_context(),
        base_url="http://dify-api.example",
        http_client=httpx.Client(transport=httpx.MockTransport(GrantAPI()._handle)),
    )
    return services.materialize({"files": files})["files"]


def upload_mapping() -> dict[str, Any]:
    return {"transfer_method": "local_file", "upload_file_id": UPLOAD_ID}


@pytest.mark.parametrize(
    ("files", "want_files"),
    [
        ([upload_mapping(), {"note": "not a file"}], 1),
        ([upload_mapping(), "not a file"], 1),
        ([upload_mapping(), {"transfer_method": "remote_url"}], 1),
        ([upload_mapping(), upload_mapping()], 2),
        ([{"transfer_method": "remote_url"}], 0),
    ],
)
def test_a_file_list_keeps_only_files(files: list[Any], want_files: int) -> None:
    materialized = materialized_files(files)

    assert len(materialized) == want_files
    assert all(isinstance(item, File) for item in materialized)


def test_a_list_that_holds_no_files_is_left_alone() -> None:
    assert materialized_files([{"note": "not a file"}, "text"]) == [
        {"note": "not a file"},
        "text",
    ]
