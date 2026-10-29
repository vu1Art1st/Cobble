"""Frida session inspection HTTP contracts."""

from pydantic import BaseModel, ConfigDict

from cobble.tools.frida_sessions import FridaSessionSnapshot


class FridaSessionResponse(BaseModel):
    """Safe process-local Frida session state."""

    model_config = ConfigDict(extra="forbid")

    session_id: str
    case_id: str
    task_id: str | None
    mode: str
    template_id: str
    package_name: str
    serial: str
    target_pid: int | None
    process_pid: int
    status: str
    output: str
    output_truncated: bool
    artifact_ids: list[str]
    started_at: str

    @classmethod
    def from_snapshot(cls, snapshot: FridaSessionSnapshot) -> "FridaSessionResponse":
        """Project a manager snapshot into the API contract."""

        return cls(
            session_id=snapshot.session_id,
            case_id=snapshot.case_id,
            task_id=snapshot.task_id,
            mode=snapshot.mode,
            template_id=snapshot.template_id,
            package_name=snapshot.package_name,
            serial=snapshot.serial,
            target_pid=snapshot.target_pid,
            process_pid=snapshot.process_pid,
            status=snapshot.status,
            output=snapshot.output,
            output_truncated=snapshot.output_truncated,
            artifact_ids=list(snapshot.artifact_ids),
            started_at=snapshot.started_at,
        )


class FridaSessionListResponse(BaseModel):
    """Sessions inside one case."""

    model_config = ConfigDict(extra="forbid")

    sessions: list[FridaSessionResponse]


class FridaTemplateListResponse(BaseModel):
    """Checksum-locked Frida template IDs."""

    model_config = ConfigDict(extra="forbid")

    template_ids: list[str]
