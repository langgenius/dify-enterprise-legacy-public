from __future__ import annotations

from collections.abc import Callable
from typing import Any, cast

import httpx
import pytest

from ssrf_proxy import (
    CONNECT_TIMEOUT_ENV,
    MAX_RETRIES_ENV,
    PROXY_ALL_URL_ENV,
    PROXY_HTTP_URL_ENV,
    PROXY_HTTPS_URL_ENV,
    READ_TIMEOUT_ENV,
    TIMEOUT_ENV,
    WRITE_TIMEOUT_ENV,
    DenyOutboundHTTPClient,
    OutboundHTTPClient,
    OutboundHTTPDeniedError,
    OutboundHTTPDisabledError,
    OutboundMaxRetriesExceededError,
    SSRFProxy,
    build_outbound_http_client,
)


@pytest.fixture(autouse=True)
def _clear_proxy_env(monkeypatch: pytest.MonkeyPatch) -> None:
    for name in (
        PROXY_ALL_URL_ENV,
        PROXY_HTTP_URL_ENV,
        PROXY_HTTPS_URL_ENV,
        MAX_RETRIES_ENV,
        TIMEOUT_ENV,
        CONNECT_TIMEOUT_ENV,
        READ_TIMEOUT_ENV,
        WRITE_TIMEOUT_ENV,
    ):
        monkeypatch.delenv(name, raising=False)


def routes(client: httpx.Client) -> dict[str, str]:
    routed: dict[str, str] = {}
    for pattern, transport in client._mounts.items():
        url = cast("Any", transport)._pool._proxy_url
        routed[pattern.pattern] = (
            f"{url.scheme.decode()}://{url.host.decode()}:{url.port}"
        )
    return routed


def test_one_proxy_url_takes_every_scheme(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setenv(PROXY_ALL_URL_ENV, "http://squid:3128")
    monkeypatch.setenv(PROXY_HTTP_URL_ENV, "http://ignored:1")

    proxy = SSRFProxy.from_env()
    assert proxy is not None

    assert routes(proxy.build_client(verify=True)) == {"all://": "http://squid:3128"}


def test_per_scheme_proxy_urls_are_mounted_by_scheme(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setenv(PROXY_HTTP_URL_ENV, "http://squid:3128")
    monkeypatch.setenv(PROXY_HTTPS_URL_ENV, "http://squid:3129")

    proxy = SSRFProxy.from_env()
    assert proxy is not None

    assert routes(proxy.build_client(verify=False)) == {
        "http://": "http://squid:3128",
        "https://": "http://squid:3129",
    }


def test_the_environments_own_proxy_variables_are_never_trusted(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setenv(PROXY_ALL_URL_ENV, "http://squid:3128")
    proxy = SSRFProxy.from_env()
    assert proxy is not None

    assert proxy.build_client(verify=True).trust_env is False
    assert proxy.build_client(verify=False).trust_env is False


def test_half_a_scheme_pair_is_not_a_configured_proxy(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setenv(PROXY_HTTP_URL_ENV, "http://squid:3128")

    assert SSRFProxy.from_env() is None
    assert isinstance(build_outbound_http_client(), DenyOutboundHTTPClient)


def test_a_configured_proxy_builds_a_routing_client(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setenv(PROXY_ALL_URL_ENV, "http://squid:3128")

    assert isinstance(build_outbound_http_client(), OutboundHTTPClient)


def stub_client(
    monkeypatch: pytest.MonkeyPatch,
    handler: Callable[[httpx.Request], httpx.Response],
) -> OutboundHTTPClient:
    monkeypatch.setenv(PROXY_ALL_URL_ENV, "http://squid:3128")
    proxy = SSRFProxy.from_env()
    assert proxy is not None
    client = OutboundHTTPClient(proxy)
    client._clients[True] = httpx.Client(transport=httpx.MockTransport(handler))
    return client


def test_a_response_travels_back_as_a_graphon_response(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    seen: list[httpx.Request] = []

    def handler(request: httpx.Request) -> httpx.Response:
        seen.append(request)
        return httpx.Response(200, json={"ok": True})

    client = stub_client(monkeypatch, handler)

    response = client.post(
        "https://vendor.example/v1", json={"q": 1}, timeout=(1, 2, 3)
    )

    assert response.status_code == 200
    assert response.content == b'{"ok":true}'
    assert seen[0].method == "POST"
    assert str(seen[0].url) == "https://vendor.example/v1"


def test_a_squid_denial_names_the_setting_that_lifts_it(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    client = stub_client(
        monkeypatch,
        lambda request: httpx.Response(403, headers={"Server": "squid/6.6"}),
    )

    with pytest.raises(OutboundHTTPDeniedError, match="SSRF_PROXY_ALLOW_PRIVATE_IPS"):
        client.get("http://10.0.0.1/admin")


def test_a_forbidden_response_from_the_origin_is_not_a_squid_denial(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    client = stub_client(monkeypatch, lambda request: httpx.Response(403))

    assert client.get("https://vendor.example/v1").status_code == 403


def test_a_retryable_status_is_retried_up_to_the_configured_count(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setenv(MAX_RETRIES_ENV, "2")
    monkeypatch.setattr("ssrf_proxy.time.sleep", lambda _: None)
    attempts = 0

    def handler(request: httpx.Request) -> httpx.Response:
        nonlocal attempts
        attempts += 1
        return httpx.Response(503)

    client = stub_client(monkeypatch, handler)

    with pytest.raises(OutboundMaxRetriesExceededError, match="maximum retries"):
        client.get("https://vendor.example/v1")
    assert attempts == 3


def test_a_transport_failure_is_raised_when_retries_are_off(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    def handler(request: httpx.Request) -> httpx.Response:
        raise httpx.ConnectError("refused", request=request)

    client = stub_client(monkeypatch, handler)

    with pytest.raises(httpx.ConnectError):
        client.get("https://vendor.example/v1", max_retries=0)


def test_an_unconfigured_runner_refuses_every_outbound_call() -> None:
    client = DenyOutboundHTTPClient()

    for call in (
        client.get,
        client.head,
        client.post,
        client.put,
        client.delete,
        client.patch,
    ):
        with pytest.raises(
            OutboundHTTPDisabledError, match="outbound http is disabled"
        ):
            call("https://vendor.example/v1")

    assert client.request_error is OutboundHTTPDisabledError
    assert client.max_retries_exceeded_error is OutboundHTTPDisabledError
