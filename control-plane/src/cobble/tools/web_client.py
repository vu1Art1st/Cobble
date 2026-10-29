"""Policy-checked HTTP client for authorized local CTF targets."""

from __future__ import annotations

import ipaddress
import socket
import urllib.error
import urllib.parse
import urllib.request
from dataclasses import dataclass
from typing import Protocol

from cobble.errors import InvalidRequestError, ToolExecutionError
from cobble.settings import WebSettings


@dataclass(frozen=True, slots=True)
class WebResponse:
    status: int
    url: str
    content_type: str
    body: bytes
    truncated: bool


class WebClient(Protocol):
    def fetch(
        self,
        *,
        method: str,
        url: str,
        headers: dict[str, str],
        body: bytes | None,
        timeout_ms: int,
    ) -> WebResponse: ...


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):  # type: ignore[no-untyped-def]
        return None


class SafeWebClient:
    """Fetch HTTP resources while rejecting disallowed network destinations."""

    def __init__(self, settings: WebSettings) -> None:
        self._settings = settings
        self._opener = urllib.request.build_opener(_NoRedirect())

    def fetch(
        self,
        *,
        method: str,
        url: str,
        headers: dict[str, str],
        body: bytes | None,
        timeout_ms: int,
    ) -> WebResponse:
        if not self._settings.enabled:
            raise InvalidRequestError(code="web.disabled", message="Web capability is disabled")
        _validate_headers(headers)
        current = url
        for _ in range(self._settings.max_redirects + 1):
            self._validate_url(current)
            request = urllib.request.Request(
                current,
                data=body,
                headers=headers,
                method=method,
            )
            try:
                with self._opener.open(request, timeout=timeout_ms / 1000) as response:
                    return self._response(
                        response.status,
                        response.geturl(),
                        response.headers.get_content_type(),
                        response.read(self._settings.max_response_bytes + 1),
                    )
            except urllib.error.HTTPError as exc:
                location = exc.headers.get("Location")
                if exc.code in {301, 302, 303, 307, 308} and location:
                    current = urllib.parse.urljoin(current, location)
                    continue
                content = exc.read(self._settings.max_response_bytes + 1)
                return self._response(
                    exc.code,
                    current,
                    exc.headers.get_content_type(),
                    content,
                )
            except (urllib.error.URLError, TimeoutError, OSError) as exc:
                raise ToolExecutionError(
                    code="web.fetch_failed",
                    message="Web request failed",
                ) from exc
        raise InvalidRequestError(
            code="web.redirect_limit",
            message="Web request exceeded the redirect limit",
        )

    def _response(self, status: int, url: str, content_type: str, content: bytes) -> WebResponse:
        truncated = len(content) > self._settings.max_response_bytes
        return WebResponse(
            status=status,
            url=url,
            content_type=content_type,
            body=content[: self._settings.max_response_bytes],
            truncated=truncated,
        )

    def _validate_url(self, raw_url: str) -> None:
        parsed = urllib.parse.urlsplit(raw_url)
        if parsed.scheme not in {"http", "https"} or not parsed.hostname:
            raise InvalidRequestError(
                code="web.url_invalid",
                message="Web URL must use HTTP or HTTPS with a hostname",
            )
        try:
            port = parsed.port or (443 if parsed.scheme == "https" else 80)
            addresses = socket.getaddrinfo(
                parsed.hostname,
                port,
                type=socket.SOCK_STREAM,
            )
        except socket.gaierror as exc:
            raise InvalidRequestError(
                code="web.host_unresolved",
                message="Web hostname could not be resolved",
            ) from exc
        if not addresses:
            raise InvalidRequestError(
                code="web.host_unresolved",
                message="Web hostname did not resolve",
            )
        for address in addresses:
            ip = ipaddress.ip_address(address[4][0])
            if ip.is_global:
                if not self._settings.allow_public:
                    raise InvalidRequestError(
                        code="web.destination_denied",
                        message="Public web destinations are disabled",
                    )
            elif not self._settings.allow_private:
                raise InvalidRequestError(
                    code="web.destination_denied",
                    message="Private web destinations are disabled",
                )


def _validate_headers(headers: dict[str, str]) -> None:
    for name, value in headers.items():
        if (
            not name
            or any(char in name for char in "\r\n:")
            or any(char in value for char in "\r\n")
        ):
            raise InvalidRequestError(
                code="web.header_invalid",
                message="Web request headers contain invalid control characters",
            )
