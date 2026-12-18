"""Bounded real-provider and MCP JSON-RPC validation probes."""

import json
import os
import re
import subprocess
from dataclasses import dataclass
from typing import Protocol, cast
from urllib.parse import urljoin, urlsplit, urlunsplit

import httpx

from cobble.errors import CobbleError, ErrorCategory
from cobble.storage.json_values import JsonObject

_MAX_RESPONSE_BYTES = 2 * 1024 * 1024
_MAX_STDIO_BYTES = 4 * 1024 * 1024
# Discovery and execution must agree on the revisions Cobble supports, or a
# server that answers one path would be approved and then fail on the other.
_MCP_PROTOCOL_VERSIONS = {"2025-06-18", "2025-03-26", "2024-11-05"}
_MCP_REQUESTED_PROTOCOL = "2025-06-18"
_TOOL_NAME = re.compile(r"^[A-Za-z][A-Za-z0-9_.-]{0,127}$")


class _ConfigurationView(Protocol):
    @property
    def config(self) -> JsonObject: ...

    @property
    def secrets(self) -> JsonObject: ...


class ProbeFailure(CobbleError):
    """Stable provider or MCP connection failure."""

    def __init__(
        self,
        *,
        code: str,
        message: str,
        hint: str | None = None,
        retryable: bool = False,
    ) -> None:
        super().__init__(
            code=code,
            category=ErrorCategory.model
            if code.startswith("model.")
            else ErrorCategory.configuration,
            message=message,
            http_status=502,
            hint=hint,
            retryable=retryable,
        )


@dataclass(frozen=True, slots=True)
class ProbeResult:
    valid: bool
    healthy: bool
    tools: tuple[JsonObject, ...]
    errors: tuple[str, ...]
    details: JsonObject


class ModelProfileProbe:
    """Validate a ModelProfile with a real models and inference request."""

    def probe(self, record: _ConfigurationView) -> ProbeResult:
        try:
            models = self.list_models(record)
            reply = self._probe_chat(record)
        except ProbeFailure as exc:
            return ProbeResult(
                valid=False,
                healthy=False,
                tools=(),
                errors=(exc.code,),
                details={"message": exc.message},
            )
        return ProbeResult(
            valid=True,
            healthy=True,
            tools=(),
            errors=(),
            details={
                "model": _config_text(record, "model"),
                "models": list(models),
                "reply": reply,
                "effective": {
                    "model": _config_text(record, "model"),
                    "max_tokens": 1,
                    "reasoning_effort": _optional_text(
                        record.config.get("reasoning_effort")
                    ),
                },
            },
        )

    def list_models(self, record: _ConfigurationView) -> tuple[str, ...]:
        models = self.discover_models(record)
        expected = _config_text(record, "model")
        if expected not in models:
            raise ProbeFailure(
                code="model.validation_model_not_found",
                message="Configured model is not present in the provider model list",
            )
        return models

    def discover_models(self, record: _ConfigurationView) -> tuple[str, ...]:
        """List provider models without requiring one configured model to match."""

        provider = _config_text(record, "provider")
        format_name = _model_format(record)
        base_url = _config_text(record, "base_url")
        api_key = _secret_text(record, "api_key")
        headers = _model_headers(provider, format_name, api_key)
        url = _endpoint(base_url, "models")
        payload = self._get_json(record, url, headers)
        data = payload.get("data")
        if not isinstance(data, list):
            raise ProbeFailure(
                code="model.validation_models_invalid",
                message="Provider models response does not contain a data list",
            )
        models = tuple(
            str(item["id"])
            for item in data
            if isinstance(item, dict) and isinstance(item.get("id"), str) and item["id"]
        )
        if not models:
            raise ProbeFailure(
                code="model.validation_models_empty",
                message="Provider returned no available models",
            )
        return models

    def _probe_chat(self, record: _ConfigurationView) -> str:
        provider = _config_text(record, "provider")
        format_name = _model_format(record)
        base_url = _config_text(record, "base_url")
        api_key = _secret_text(record, "api_key")
        headers = _model_headers(provider, format_name, api_key)
        headers["content-type"] = "application/json"
        if format_name == "anthropic":
            url = _endpoint(base_url, "messages")
            body: JsonObject = {
                "model": _config_text(record, "model"),
                "max_tokens": 1,
                "messages": [{"role": "user", "content": "Reply with OK."}],
            }
        elif format_name == "openai-responses":
            url = _endpoint(base_url, "responses")
            body = {
                "model": _config_text(record, "model"),
                "input": "Reply with OK.",
                "max_output_tokens": 1,
                "stream": False,
            }
        else:
            url = _endpoint(base_url, "chat/completions")
            body = {
                "model": _config_text(record, "model"),
                "messages": [{"role": "user", "content": "Reply with OK."}],
                "max_tokens": 1,
                "stream": False,
            }
        payload = self._post_json(record, url, headers, body)
        if format_name == "anthropic":
            content = payload.get("content")
            if not isinstance(content, list) or not content:
                raise ProbeFailure(
                    code="model.validation_response_invalid",
                    message="Provider returned no basic Anthropic response content",
                )
            parts = [
                str(item.get("text", ""))
                for item in content
                if isinstance(item, dict) and isinstance(item.get("text"), str)
            ]
            return "".join(parts)[:400]
        if format_name == "openai-responses":
            output_text = payload.get("output_text")
            if isinstance(output_text, str):
                return output_text[:400]
            output = payload.get("output")
            if not isinstance(output, list) or not output:
                raise ProbeFailure(
                    code="model.validation_response_invalid",
                    message="Provider returned no basic Responses output content",
                )
            parts = []
            for item in output:
                if not isinstance(item, dict):
                    continue
                content = item.get("content")
                if not isinstance(content, list):
                    continue
                for block in content:
                    if isinstance(block, dict) and isinstance(block.get("text"), str):
                        text = block["text"]
                        if isinstance(text, str):
                            parts.append(text)
            return "".join(parts)[:400]
        choices = payload.get("choices")
        if not isinstance(choices, list) or not choices:
            raise ProbeFailure(
                code="model.validation_response_invalid",
                message="Provider returned no basic OpenAI-compatible response choice",
            )
        first = choices[0]
        message = first.get("message") if isinstance(first, dict) else None
        if isinstance(message, dict):
            content = message.get("content")
            if isinstance(content, str):
                return content[:400]
        return ""

    def _get_json(
        self,
        record: _ConfigurationView,
        url: str,
        headers: dict[str, str],
    ) -> JsonObject:
        timeout = _number(_record_value(record, "request_timeout_seconds"), 30.0)
        try:
            with self._client(record, timeout) as client:
                return _read_json_response(
                    client,
                    "GET",
                    url,
                    headers=headers,
                )
        except httpx.HTTPError as exc:
            raise _http_error(exc) from exc

    def _post_json(
        self,
        record: _ConfigurationView,
        url: str,
        headers: dict[str, str],
        body: JsonObject,
    ) -> JsonObject:
        timeout = _number(_record_value(record, "request_timeout_seconds"), 30.0)
        try:
            with self._client(record, timeout) as client:
                return _read_json_response(
                    client,
                    "POST",
                    url,
                    headers=headers,
                    body=body,
                )
        except httpx.HTTPError as exc:
            raise _http_error(exc) from exc

    def _client(self, record: _ConfigurationView, timeout: float) -> httpx.Client:
        proxy = _optional_text(record.config.get("proxy"))
        return httpx.Client(
            timeout=httpx.Timeout(timeout, connect=min(timeout, 10.0)),
            follow_redirects=False,
            proxy=proxy,
            trust_env=proxy is not None,
        )


class McpProbe:
    """Execute initialize and tools/list over HTTP, SSE, or stdio."""

    def probe(self, record: _ConfigurationView, *, discover: bool) -> ProbeResult:
        try:
            tools = self._probe(record, discover=discover)
        except ProbeFailure as exc:
            return ProbeResult(
                valid=False,
                healthy=False,
                tools=(),
                errors=(exc.code,),
                details={"message": exc.message},
            )
        return ProbeResult(
            valid=True,
            healthy=True,
            tools=tools,
            errors=(),
            details={"tool_count": len(tools)},
        )

    def _probe(self, record: _ConfigurationView, *, discover: bool) -> tuple[JsonObject, ...]:
        transport = _config_text(record, "transport")
        if transport == "stdio":
            tools = self._probe_stdio(record, discover=discover)
        elif transport in {"http", "sse"}:
            tools = self._probe_http(record, discover=discover)
        else:
            raise ProbeFailure(
                code="mcp.transport_invalid",
                message="MCP transport must be stdio, http, or sse",
            )
        if not discover:
            return ()
        return _normalize_tools(tools)

    def _probe_http(
        self,
        record: _ConfigurationView,
        *,
        discover: bool,
    ) -> list[object]:
        timeout = _number(_record_value(record, "timeout_seconds"), 30.0)
        url = _config_text(record, "url")
        headers = _secret_headers(record, "headers")
        headers.setdefault("accept", "application/json, text/event-stream")
        headers.setdefault("content-type", "application/json")
        try:
            with httpx.Client(
                timeout=httpx.Timeout(timeout, connect=min(timeout, 10.0)),
                follow_redirects=False,
                trust_env=False,
            ) as client:
                if _config_text(record, "transport") == "sse":
                    url = _sse_endpoint(client, url, headers)
                initialize = _rpc_request(
                    1,
                    "initialize",
                    {
                        "protocolVersion": _MCP_REQUESTED_PROTOCOL,
                        "capabilities": {},
                        "clientInfo": {"name": "cobble-control-plane", "version": "0.1.0"},
                    },
                )
                response, session_id = _post_rpc(client, url, headers, initialize)
                _validate_initialize(response)
                if session_id:
                    headers["mcp-session-id"] = session_id
                _post_rpc_optional(
                    client,
                    url,
                    headers,
                    _rpc_notification("notifications/initialized", {}),
                )
                if not discover:
                    return []
                tools_response, _ = _post_rpc(
                    client,
                    url,
                    headers,
                    _rpc_request(2, "tools/list", {}),
                )
                return _tools_from_response(tools_response)
        except httpx.HTTPError as exc:
            raise _http_error(exc, "mcp") from exc

    def _probe_stdio(
        self,
        record: _ConfigurationView,
        *,
        discover: bool,
    ) -> list[object]:
        command = record.config.get("command")
        if (
            not isinstance(command, list)
            or not command
            or not all(isinstance(item, str) and item for item in command)
        ):
            raise ProbeFailure(
                code="mcp.stdio_command_invalid",
                message="stdio MCP command must be a non-empty string list",
            )
        timeout = _number(_record_value(record, "timeout_seconds"), 30.0)
        environment = os.environ.copy()
        environment.update(_secret_environment(record))
        requests = [
            _rpc_request(
                1,
                "initialize",
                {
                    "protocolVersion": _MCP_REQUESTED_PROTOCOL,
                    "capabilities": {},
                    "clientInfo": {"name": "cobble-control-plane", "version": "0.1.0"},
                },
            ),
            _rpc_notification("notifications/initialized", {}),
        ]
        if discover:
            requests.append(_rpc_request(2, "tools/list", {}))
        payload = "".join(json.dumps(item, separators=(",", ":")) + "\n" for item in requests)
        command_values = [str(item) for item in command]
        try:
            process = subprocess.Popen(
                command_values,
                stdin=subprocess.PIPE,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                text=True,
                env=environment,
            )
            stdout, stderr = process.communicate(payload, timeout=timeout)
        except subprocess.TimeoutExpired as exc:
            process.kill()
            process.communicate()
            raise ProbeFailure(
                code="mcp.timeout",
                message="MCP stdio handshake timed out",
                retryable=True,
            ) from exc
        except OSError as exc:
            raise ProbeFailure(
                code="mcp.transport_failed",
                message="MCP stdio process could not be started",
            ) from exc
        del stderr
        if len(stdout.encode("utf-8")) > _MAX_STDIO_BYTES:
            raise ProbeFailure(
                code="mcp.response_too_large",
                message="MCP stdio response exceeded the safe limit",
            )
        responses = _parse_stdio_responses(stdout)
        initialize = responses.get(1)
        if initialize is None:
            raise ProbeFailure(
                code="mcp.protocol_invalid",
                message="MCP stdio server did not return an initialize response",
            )
        _validate_initialize(initialize)
        if not discover:
            return []
        tools_response = responses.get(2)
        if tools_response is None:
            raise ProbeFailure(
                code="mcp.protocol_invalid",
                message="MCP stdio server did not return tools/list",
            )
        return _tools_from_response(tools_response)


def _read_json_response(
    client: httpx.Client,
    method: str,
    url: str,
    *,
    headers: dict[str, str],
    body: JsonObject | None = None,
) -> JsonObject:
    with client.stream(method, url, headers=headers, json=body) as response:
        _raise_http_status(response.status_code, "model")
        data = b"".join(response.iter_bytes())
    if len(data) > _MAX_RESPONSE_BYTES:
        raise ProbeFailure(
            code="model.validation_response_too_large",
            message="Provider response exceeded the safe limit",
        )
    try:
        value = json.loads(data)
    except json.JSONDecodeError as exc:
        raise ProbeFailure(
            code="model.validation_response_invalid",
            message="Provider returned invalid JSON",
        ) from exc
    if not isinstance(value, dict):
        raise ProbeFailure(
            code="model.validation_response_invalid",
            message="Provider response must be a JSON object",
        )
    return cast("JsonObject", value)


def _post_rpc(
    client: httpx.Client,
    url: str,
    headers: dict[str, str],
    payload: JsonObject,
) -> tuple[JsonObject, str | None]:
    with client.stream("POST", url, headers=headers, json=payload) as response:
        _raise_http_status(response.status_code, "mcp")
        session_id = response.headers.get("mcp-session-id")
        content_type = response.headers.get("content-type", "")
        data = b"".join(response.iter_bytes())
    if len(data) > _MAX_RESPONSE_BYTES:
        raise ProbeFailure(
            code="mcp.response_too_large",
            message="MCP response exceeded the safe limit",
        )
    if "text/event-stream" in content_type:
        parsed = _json_from_sse(data)
    else:
        try:
            parsed = json.loads(data) if data else None
        except json.JSONDecodeError as exc:
            raise ProbeFailure(
                code="mcp.protocol_invalid",
                message="MCP server returned invalid JSON-RPC",
            ) from exc
    if not isinstance(parsed, dict):
        raise ProbeFailure(
            code="mcp.protocol_invalid",
            message="MCP server returned no JSON-RPC object",
        )
    _validate_rpc_envelope(parsed)
    return cast("JsonObject", parsed), session_id


def _post_rpc_optional(
    client: httpx.Client,
    url: str,
    headers: dict[str, str],
    payload: JsonObject,
) -> None:
    with client.stream("POST", url, headers=headers, json=payload) as response:
        if response.status_code not in {200, 202, 204}:
            _raise_http_status(response.status_code, "mcp")


def _sse_endpoint(client: httpx.Client, url: str, headers: dict[str, str]) -> str:
    with client.stream("GET", url, headers={**headers, "accept": "text/event-stream"}) as response:
        _raise_http_status(response.status_code, "mcp")
        event_name = ""
        data_lines: list[str] = []
        for line in response.iter_lines():
            if line.startswith("event:"):
                event_name = line.partition(":")[2].strip()
            elif line.startswith("data:"):
                data_lines.append(line.partition(":")[2].strip())
            elif not line and data_lines:
                data = "\n".join(data_lines)
                if event_name == "endpoint":
                    return urljoin(url, data)
                event_name = ""
                data_lines = []
    raise ProbeFailure(
        code="mcp.protocol_invalid",
        message="MCP SSE stream did not provide an endpoint event",
    )


def _raise_http_status(status: int, domain: str) -> None:
    if 200 <= status < 300:
        return
    if domain == "model":
        if status == 401:
            code = "model.validation_unauthorized"
        elif status == 403:
            code = "model.validation_forbidden"
        elif status == 429:
            code = "model.validation_rate_limited"
        elif status >= 500:
            code = "model.validation_upstream_failed"
        else:
            code = "model.validation_http_failed"
    else:
        if status in {401, 403}:
            code = "mcp.auth_failed"
        elif status == 429:
            code = "mcp.rate_limited"
        elif status >= 500:
            code = "mcp.upstream_failed"
        else:
            code = "mcp.protocol_invalid"
    raise ProbeFailure(
        code=code,
        message=f"{domain} endpoint returned HTTP {status}",
        retryable=status == 429 or status >= 500,
    )


def _validate_initialize(payload: JsonObject) -> None:
    _validate_rpc_envelope(payload)
    result = payload.get("result")
    if not isinstance(result, dict):
        raise ProbeFailure(
            code="mcp.protocol_invalid",
            message="MCP initialize response is missing result",
        )
    version = result.get("protocolVersion")
    if version not in _MCP_PROTOCOL_VERSIONS:
        raise ProbeFailure(
            code="mcp.protocol_version_unsupported",
            message="MCP server selected an unsupported protocol version",
        )


def _validate_rpc_envelope(payload: JsonObject) -> None:
    if payload.get("jsonrpc") != "2.0":
        raise ProbeFailure(
            code="mcp.protocol_invalid",
            message="MCP response is not JSON-RPC 2.0",
        )
    if "error" in payload:
        error = payload.get("error")
        code = error.get("code") if isinstance(error, dict) else None
        raise ProbeFailure(
            code="mcp.rpc_error",
            message=f"MCP JSON-RPC error {code if code is not None else 'unknown'}",
        )


def _tools_from_response(payload: JsonObject) -> list[object]:
    result = payload.get("result")
    if not isinstance(result, dict) or not isinstance(result.get("tools"), list):
        raise ProbeFailure(
            code="mcp.protocol_invalid",
            message="MCP tools/list response is missing tools",
        )
    return list(cast("list[object]", result["tools"]))


def _normalize_tools(tools: list[object]) -> tuple[JsonObject, ...]:
    names: set[str] = set()
    normalized: list[JsonObject] = []
    for tool in tools:
        if not isinstance(tool, dict):
            raise ProbeFailure(
                code="mcp.tool_schema_invalid",
                message="MCP tool definition must be an object",
            )
        name = tool.get("name")
        schema = tool.get("inputSchema")
        if not isinstance(name, str) or not _TOOL_NAME.fullmatch(name):
            raise ProbeFailure(
                code="mcp.tool_name_invalid",
                message="MCP tool name is invalid",
            )
        if name in names:
            raise ProbeFailure(
                code="mcp.tool_duplicate",
                message="MCP discovery returned duplicate tool names",
            )
        if not isinstance(schema, dict) or schema.get("type") != "object":
            raise ProbeFailure(
                code="mcp.tool_schema_invalid",
                message="MCP tool inputSchema must be a JSON object schema",
            )
        schema_json = json.dumps(schema, ensure_ascii=False, sort_keys=True, separators=(",", ":"))
        if len(schema_json.encode("utf-8")) > 64 * 1024:
            raise ProbeFailure(
                code="mcp.tool_schema_too_large",
                message="MCP tool schema exceeds 64 KiB",
            )
        description = tool.get("description")
        names.add(name)
        normalized.append(
            cast(
                "JsonObject",
                {
                    "name": name,
                    "description": str(description)[:4000] if isinstance(description, str) else "",
                    "input_schema": cast("JsonObject", schema),
                    "allowlist_status": "pending",
                    "execution_allowed": False,
                },
            )
        )
    return tuple(normalized)


def _parse_stdio_responses(stdout: str) -> dict[int, JsonObject]:
    responses: dict[int, JsonObject] = {}
    for line in stdout.splitlines():
        if not line.strip():
            continue
        try:
            value = json.loads(line)
        except json.JSONDecodeError as exc:
            raise ProbeFailure(
                code="mcp.protocol_invalid",
                message="MCP stdio server emitted invalid JSON-RPC",
            ) from exc
        if not isinstance(value, dict):
            raise ProbeFailure(
                code="mcp.protocol_invalid",
                message="MCP stdio response must be a JSON object",
            )
        payload = cast("JsonObject", value)
        _validate_rpc_envelope(payload)
        request_id = payload.get("id")
        if isinstance(request_id, int):
            responses[request_id] = payload
    return responses


def _json_from_sse(data: bytes) -> object:
    for line in data.decode("utf-8", errors="replace").splitlines():
        if line.startswith("data:"):
            value = line.partition(":")[2].strip()
            try:
                return json.loads(value)
            except json.JSONDecodeError:
                break
    raise ProbeFailure(
        code="mcp.protocol_invalid",
        message="MCP SSE response did not contain a valid data event",
    )


def _rpc_request(request_id: int, method: str, params: JsonObject) -> JsonObject:
    return {"jsonrpc": "2.0", "id": request_id, "method": method, "params": params}


def _rpc_notification(method: str, params: JsonObject) -> JsonObject:
    return {"jsonrpc": "2.0", "method": method, "params": params}


def _http_error(exc: httpx.HTTPError, domain: str = "model") -> ProbeFailure:
    text = str(exc).lower()
    if isinstance(exc, httpx.TimeoutException):
        return ProbeFailure(
            code=f"{domain}.timeout",
            message="Connection timed out",
            retryable=True,
        )
    if domain == "mcp":
        return ProbeFailure(
            code="mcp.transport_failed",
            message="MCP transport failed",
            retryable=True,
        )
    if "certificate" in text or "ssl" in text or "tls" in text:
        return ProbeFailure(
            code="model.validation_tls_failed",
            message="TLS validation failed",
        )
    if "name or service not known" in text or "nodename" in text or "dns" in text:
        return ProbeFailure(
            code="model.validation_dns_failed",
            message="DNS resolution failed",
        )
    return ProbeFailure(
        code="model.validation_connection_failed",
        message="Connection failed",
        retryable=True,
    )


def _model_format(record: _ConfigurationView) -> str:
    raw = _config_text(record, "format")
    if raw in {"openai", "anthropic", "openai-responses"}:
        return raw
    if raw:
        raise ProbeFailure(
            code="model.validation_format_unsupported",
            message="ModelProfile format is not supported by the real validator",
        )
    return "anthropic" if _config_text(record, "provider") == "anthropic" else "openai"


def _model_headers(provider: str, format_name: str, api_key: str | None) -> dict[str, str]:
    if format_name == "anthropic":
        headers = {"anthropic-version": "2023-06-01"}
        if api_key:
            headers["x-api-key"] = api_key
        return headers
    if provider not in {"openai", "openai-compatible", "deepseek"}:
        raise ProbeFailure(
            code="model.validation_provider_unsupported",
            message="ModelProfile provider is not supported by the real validator",
        )
    return {"authorization": f"Bearer {api_key}"} if api_key else {}


def _endpoint(base_url: str, suffix: str) -> str:
    parsed = urlsplit(base_url)
    if parsed.scheme not in {"http", "https"} or not parsed.netloc or parsed.username:
        raise ProbeFailure(
            code="model.validation_url_invalid",
            message="ModelProfile base_url must be a safe HTTP(S) URL",
        )
    clean_path = parsed.path.rstrip("/")
    for terminal in ("/chat/completions", "/models", "/messages", "/responses"):
        if clean_path.endswith(terminal):
            clean_path = clean_path[: -len(terminal)]
    path = f"{clean_path}/{suffix}".lstrip("/")
    return urlunsplit((parsed.scheme, parsed.netloc, f"/{path}", "", ""))


def _secret_headers(record: _ConfigurationView, key: str) -> dict[str, str]:
    value = record.secrets.get(key)
    if not isinstance(value, dict):
        return {}
    return {str(name): str(secret) for name, secret in value.items() if _safe_name(name)}


def _secret_environment(record: _ConfigurationView) -> dict[str, str]:
    value = record.secrets.get("environment")
    if not isinstance(value, dict):
        return {}
    return {str(name): str(secret) for name, secret in value.items() if _safe_name(name)}


def _safe_name(value: object) -> bool:
    return isinstance(value, str) and bool(value) and len(value) <= 256 and "\x00" not in value


def _config_text(record: _ConfigurationView, key: str) -> str:
    value = record.config.get(key)
    return value if isinstance(value, str) else ""


def _record_value(record: _ConfigurationView, key: str) -> object:
    return record.config.get(key)


def _secret_text(record: _ConfigurationView, key: str) -> str | None:
    value = record.secrets.get(key)
    return value if isinstance(value, str) and value else None


def _optional_text(value: object) -> str | None:
    return value if isinstance(value, str) and value else None


def _number(value: object, default: float) -> float:
    if isinstance(value, (int, float)) and not isinstance(value, bool):
        return float(value)
    return default
