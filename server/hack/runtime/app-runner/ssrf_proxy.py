"""Outbound HTTP for URLs the runner did not choose.

A URL reaches this module because a user's DSL, a run request or a model
vendor's response named it, so it is routed through the operator's forward
proxy instead of being dialled from inside the cluster. Mirrors dify's
api/core/helper/ssrf_proxy.py.
"""

from __future__ import annotations

import logging
import os
import time
from collections.abc import Sequence
from dataclasses import dataclass
from typing import Any, NoReturn, override

import httpx
from graphon.http import HttpClientProtocol, HttpResponse

logger = logging.getLogger(__name__)

PROXY_ALL_URL_ENV = "SSRF_PROXY_ALL_URL"
PROXY_HTTP_URL_ENV = "SSRF_PROXY_HTTP_URL"
PROXY_HTTPS_URL_ENV = "SSRF_PROXY_HTTPS_URL"
MAX_RETRIES_ENV = "SSRF_DEFAULT_MAX_RETRIES"
TIMEOUT_ENV = "SSRF_DEFAULT_TIME_OUT"
CONNECT_TIMEOUT_ENV = "SSRF_DEFAULT_CONNECT_TIME_OUT"
READ_TIMEOUT_ENV = "SSRF_DEFAULT_READ_TIME_OUT"
WRITE_TIMEOUT_ENV = "SSRF_DEFAULT_WRITE_TIME_OUT"

_DEFAULT_MAX_RETRIES = 3
_DEFAULT_TIMEOUT_SECONDS = 5.0
_BACKOFF_FACTOR = 0.5
_RETRY_STATUSES = frozenset({429, 500, 502, 503, 504})
_PROXY_DENIAL_STATUSES = frozenset({401, 403})
_TIMEOUT_COMPONENT_COUNT = 3


class OutboundHTTPDeniedError(Exception):
    """The forward proxy refused to reach the destination."""


class OutboundHTTPDisabledError(Exception):
    """No forward proxy is configured, so outbound HTTP is refused."""


class OutboundMaxRetriesExceededError(Exception):
    """Every attempt at an outbound request failed."""


@dataclass(frozen=True, slots=True)
class SSRFProxy:
    all_url: str
    http_url: str
    https_url: str

    @classmethod
    def from_env(cls) -> SSRFProxy | None:
        all_url = _env(PROXY_ALL_URL_ENV)
        http_url = _env(PROXY_HTTP_URL_ENV)
        https_url = _env(PROXY_HTTPS_URL_ENV)
        if not all_url and not (http_url and https_url):
            return None
        return cls(all_url=all_url, http_url=http_url, https_url=https_url)

    def build_client(self, *, verify: bool) -> httpx.Client:
        # trust_env stays off: HTTP_PROXY or NO_PROXY in the pod's environment
        # would otherwise decide the route instead of the mounts below.
        if self.all_url:
            return httpx.Client(proxy=self.all_url, verify=verify, trust_env=False)
        return httpx.Client(
            mounts={
                "http://": httpx.HTTPTransport(proxy=self.http_url, verify=verify),
                "https://": httpx.HTTPTransport(proxy=self.https_url, verify=verify),
            },
            verify=verify,
            trust_env=False,
        )


class OutboundHTTPClient(HttpClientProtocol):
    """Graphon's HTTP client, routed through the forward proxy."""

    def __init__(self, proxy: SSRFProxy) -> None:
        self._proxy = proxy
        self._max_retries = _env_int(MAX_RETRIES_ENV, _DEFAULT_MAX_RETRIES)
        self._timeout = httpx.Timeout(
            timeout=_env_float(TIMEOUT_ENV, _DEFAULT_TIMEOUT_SECONDS),
            connect=_env_float(CONNECT_TIMEOUT_ENV, _DEFAULT_TIMEOUT_SECONDS),
            read=_env_float(READ_TIMEOUT_ENV, _DEFAULT_TIMEOUT_SECONDS),
            write=_env_float(WRITE_TIMEOUT_ENV, _DEFAULT_TIMEOUT_SECONDS),
        )
        # Built on first use so a client forked from the parent never inherits
        # a connection pool the parent opened.
        self._clients: dict[bool, httpx.Client] = {}

    @property
    @override
    def max_retries_exceeded_error(self) -> type[Exception]:
        return OutboundMaxRetriesExceededError

    @property
    @override
    def request_error(self) -> type[Exception]:
        return httpx.RequestError

    @override
    def get(
        self, url: str, max_retries: int | None = None, **kwargs: Any
    ) -> HttpResponse:
        return self._request("GET", url, max_retries, kwargs)

    @override
    def head(
        self, url: str, max_retries: int | None = None, **kwargs: Any
    ) -> HttpResponse:
        return self._request("HEAD", url, max_retries, kwargs)

    @override
    def post(
        self, url: str, max_retries: int | None = None, **kwargs: Any
    ) -> HttpResponse:
        return self._request("POST", url, max_retries, kwargs)

    @override
    def put(
        self, url: str, max_retries: int | None = None, **kwargs: Any
    ) -> HttpResponse:
        return self._request("PUT", url, max_retries, kwargs)

    @override
    def delete(
        self, url: str, max_retries: int | None = None, **kwargs: Any
    ) -> HttpResponse:
        return self._request("DELETE", url, max_retries, kwargs)

    @override
    def patch(
        self, url: str, max_retries: int | None = None, **kwargs: Any
    ) -> HttpResponse:
        return self._request("PATCH", url, max_retries, kwargs)

    def _client(self, *, verify: bool) -> httpx.Client:
        client = self._clients.get(verify)
        if client is None:
            client = self._proxy.build_client(verify=verify)
            self._clients[verify] = client
        return client

    def _request(
        self,
        method: str,
        url: str,
        max_retries: int | None,
        kwargs: dict[str, Any],
    ) -> HttpResponse:
        request_kwargs = dict(kwargs)
        verify = bool(request_kwargs.pop("ssl_verify", True))
        send_kwargs: dict[str, Any] = {
            "follow_redirects": bool(request_kwargs.pop("follow_redirects", False))
        }
        if "auth" in request_kwargs:
            send_kwargs["auth"] = request_kwargs.pop("auth")
        request_kwargs["timeout"] = self._resolve_timeout(request_kwargs.get("timeout"))

        client = self._client(verify=verify)
        retries = self._max_retries if max_retries is None else max_retries
        for attempt in range(retries + 1):
            try:
                response = client.send(
                    client.build_request(method, url, **request_kwargs), **send_kwargs
                )
            except httpx.RequestError as error:
                logger.warning(
                    "outbound %s %s failed on attempt %d: %s",
                    method,
                    url,
                    attempt + 1,
                    error,
                )
                if retries == 0:
                    raise
            else:
                _refuse_proxy_denial(url, response)
                if response.status_code not in _RETRY_STATUSES or retries == 0:
                    return HttpResponse.from_httpx(response)
                logger.warning(
                    "outbound %s %s returned retryable status %d",
                    method,
                    url,
                    response.status_code,
                )
                response.close()
            if attempt < retries:
                time.sleep(_BACKOFF_FACTOR * 2**attempt)
        raise OutboundMaxRetriesExceededError(
            f"reached maximum retries ({retries}) for {url}"
        )

    def _resolve_timeout(self, timeout: Any) -> Any:
        if timeout is None:
            return self._timeout
        if isinstance(timeout, Sequence) and not isinstance(timeout, str):
            if len(timeout) != _TIMEOUT_COMPONENT_COUNT:
                raise ValueError(
                    "timeout sequence must contain connect, read and write values"
                )
            connect, read, write = timeout
            return httpx.Timeout(timeout=None, connect=connect, read=read, write=write)
        return timeout


class DenyOutboundHTTPClient(HttpClientProtocol):
    """Graphon's HTTP client when no forward proxy is configured."""

    @property
    @override
    def max_retries_exceeded_error(self) -> type[Exception]:
        return OutboundHTTPDisabledError

    # A node reports whatever request_error names, so naming this one turns a
    # refused call into an ordinary node failure instead of a crash.
    @property
    @override
    def request_error(self) -> type[Exception]:
        return OutboundHTTPDisabledError

    @override
    def get(
        self, url: str, max_retries: int | None = None, **kwargs: Any
    ) -> HttpResponse:
        _refuse(url)

    @override
    def head(
        self, url: str, max_retries: int | None = None, **kwargs: Any
    ) -> HttpResponse:
        _refuse(url)

    @override
    def post(
        self, url: str, max_retries: int | None = None, **kwargs: Any
    ) -> HttpResponse:
        _refuse(url)

    @override
    def put(
        self, url: str, max_retries: int | None = None, **kwargs: Any
    ) -> HttpResponse:
        _refuse(url)

    @override
    def delete(
        self, url: str, max_retries: int | None = None, **kwargs: Any
    ) -> HttpResponse:
        _refuse(url)

    @override
    def patch(
        self, url: str, max_retries: int | None = None, **kwargs: Any
    ) -> HttpResponse:
        _refuse(url)


_outbound_client: HttpClientProtocol | None = None


def outbound_http_client() -> HttpClientProtocol:
    """The one client every untrusted URL in this process travels through."""
    global _outbound_client
    if _outbound_client is None:
        _outbound_client = build_outbound_http_client()
    return _outbound_client


def build_outbound_http_client() -> HttpClientProtocol:
    proxy = SSRFProxy.from_env()
    if proxy is None:
        logger.warning(
            "no ssrf proxy configured (%s, or both %s and %s): every outbound "
            "http call an app makes will be refused",
            PROXY_ALL_URL_ENV,
            PROXY_HTTP_URL_ENV,
            PROXY_HTTPS_URL_ENV,
        )
        return DenyOutboundHTTPClient()
    return OutboundHTTPClient(proxy)


def _refuse(url: str) -> NoReturn:
    raise OutboundHTTPDisabledError(
        f"outbound http is disabled and {url} cannot be reached: the ssrf "
        f"proxy is not configured, set {PROXY_ALL_URL_ENV} or both "
        f"{PROXY_HTTP_URL_ENV} and {PROXY_HTTPS_URL_ENV}"
    )


def _refuse_proxy_denial(url: str, response: httpx.Response) -> None:
    if response.status_code not in _PROXY_DENIAL_STATUSES:
        return
    identity = f"{response.headers.get('server', '')} {response.headers.get('via', '')}"
    if "squid" not in identity.lower():
        return
    response.close()
    raise OutboundHTTPDeniedError(
        f"the ssrf proxy refused {url}: it resolves to a private, loopback or "
        f"link-local address. Allow it on the proxy with e.g. "
        f"SSRF_PROXY_ALLOW_PRIVATE_IPS=172.21.0.0/16."
    )


def _env(name: str) -> str:
    return os.environ.get(name, "").strip()


def _env_int(name: str, fallback: int) -> int:
    value = _env(name)
    return int(value) if value else fallback


def _env_float(name: str, fallback: float) -> float:
    value = _env(name)
    return float(value) if value else fallback
