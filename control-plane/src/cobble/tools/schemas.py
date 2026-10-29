"""Typed argument models for registered tool actions."""

from typing import Literal

from pydantic import AnyHttpUrl, BaseModel, ConfigDict, Field


class _StrictArguments(BaseModel):
    model_config = ConfigDict(extra="forbid")


class EmptyArguments(_StrictArguments):
    """Action accepts no arguments."""


class DeviceInfoArguments(_StrictArguments):
    serial: str | None = Field(
        default=None,
        pattern=r"^[A-Za-z0-9._:-]{1,128}$",
    )


class DeviceInstallArguments(_StrictArguments):
    artifact_id: str = Field(pattern=r"^art_[0-9a-f]{32}$")
    serial: str | None = Field(
        default=None,
        pattern=r"^[A-Za-z0-9._:-]{1,128}$",
    )


class FridaPreflightArguments(_StrictArguments):
    package_name: str | None = Field(
        default=None,
        pattern=r"^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$",
    )
    serial: str | None = Field(
        default=None,
        pattern=r"^[A-Za-z0-9._:-]{1,128}$",
    )


class FridaStartArguments(_StrictArguments):
    package_name: str = Field(
        pattern=r"^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$",
    )
    serial: str | None = Field(
        default=None,
        pattern=r"^[A-Za-z0-9._:-]{1,128}$",
    )
    spawn: bool = False


class FridaPsArguments(_StrictArguments):
    serial: str | None = Field(
        default=None,
        pattern=r"^[A-Za-z0-9._:-]{1,128}$",
    )


class FridaSpawnArguments(_StrictArguments):
    package_name: str = Field(
        pattern=r"^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$",
    )
    serial: str | None = Field(
        default=None,
        pattern=r"^[A-Za-z0-9._:-]{1,128}$",
    )


class FridaAttachArguments(FridaSpawnArguments):
    """Attach to an already running package."""


class FridaSpawnTemplateArguments(FridaSpawnArguments):
    template_id: str = Field(
        default="heartbeat",
        pattern=r"^[a-z][a-z0-9_]{0,63}$",
    )


class FridaSessionArguments(_StrictArguments):
    session_id: str = Field(pattern=r"^fs_[0-9a-f]{32}$")


class FridaStopArguments(FridaSessionArguments):
    """Stop one managed Frida session."""


class FridaJavaSmokeArguments(_StrictArguments):
    package_name: str = Field(
        pattern=r"^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$",
    )
    serial: str | None = Field(
        default=None,
        pattern=r"^[A-Za-z0-9._:-]{1,128}$",
    )
    mode: Literal["attach", "spawn"] = "attach"


class JadxClassArguments(_StrictArguments):
    artifact_id: str = Field(pattern=r"^art_[0-9a-f]{32}$")
    class_name: str = Field(
        pattern=r"^[A-Za-z_$][A-Za-z0-9_$]*(\.[A-Za-z_$][A-Za-z0-9_$]*)+$",
        max_length=512,
    )


class NetworkSummaryArguments(_StrictArguments):
    capture_id: str | None = Field(
        default=None,
        pattern=r"^[A-Za-z0-9._-]{1,128}$",
    )


class EvidenceSearchArguments(_StrictArguments):
    query: str = Field(min_length=1, max_length=500)
    limit: int = Field(default=20, ge=1, le=100)


class ShellRunArguments(_StrictArguments):
    command: str = Field(min_length=1, max_length=8192)
    timeout_ms: int = Field(default=30000, ge=100, le=300000)


class WebFetchArguments(_StrictArguments):
    url: AnyHttpUrl
    method: Literal["GET", "POST"] = "GET"
    body: str | None = Field(default=None, max_length=1048576)
    headers: dict[str, str] = Field(default_factory=dict, max_length=32)
    timeout_ms: int = Field(default=30000, ge=100, le=300000)


class SubagentSpawnArguments(_StrictArguments):
    goal: str = Field(min_length=1, max_length=4000)
    budget_tokens: int | None = Field(default=None, ge=1000, le=1000000)


class SubagentStatusArguments(_StrictArguments):
    task_id: str = Field(pattern=r"^task_[0-9a-f]{32}$")


class SubagentCancelArguments(SubagentStatusArguments):
    """Cancel one child task by ID."""


ARGUMENT_MODELS: dict[str, type[BaseModel]] = {
    "empty": EmptyArguments,
    "device_info": DeviceInfoArguments,
    "device_install": DeviceInstallArguments,
    "frida_preflight": FridaPreflightArguments,
    "frida_start": FridaStartArguments,
    "frida_ps": FridaPsArguments,
    "frida_spawn": FridaSpawnArguments,
    "frida_attach": FridaAttachArguments,
    "frida_spawn_template": FridaSpawnTemplateArguments,
    "frida_session": FridaSessionArguments,
    "frida_stop": FridaStopArguments,
    "frida_java_smoke": FridaJavaSmokeArguments,
    "jadx_class": JadxClassArguments,
    "network_summary": NetworkSummaryArguments,
    "evidence_search": EvidenceSearchArguments,
    "shell_run": ShellRunArguments,
    "web_fetch": WebFetchArguments,
    "subagent_spawn": SubagentSpawnArguments,
    "subagent_status": SubagentStatusArguments,
    "subagent_cancel": SubagentCancelArguments,
}
