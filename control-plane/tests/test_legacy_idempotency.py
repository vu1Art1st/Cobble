"""Phase 3D: legacy mutations are classified, and their removal is dated."""

from __future__ import annotations

from uuid import uuid4

import pytest
from fastapi.testclient import TestClient

from cobble.api.compat import (
    FACT_MUTATIONS,
    IDEMPOTENT_CONTROLS,
    NATIVE_FACT_MUTATIONS,
    SUNSET_DATE,
    SUNSET_RELEASE,
    decide,
    deprecation_headers,
)
from cobble.app import create_app
from cobble.settings import SettingsStore

CASE_BODY = {"name": "Legacy case", "scope": "Local CTF sample"}


def _policy(pattern: str) -> str:
    """Turn a route template into the concrete path a client would call."""

    parts: list[str] = []
    for segment in pattern.split("/"):
        if segment.startswith("{") and segment.endswith("}"):
            parts.append(f"{segment[1:-1]}_1")
        else:
            parts.append(segment)
    return "/".join(parts)


@pytest.mark.parametrize(("method", "template", "successor"), FACT_MUTATIONS)
def test_every_fact_mutation_requires_a_key_in_production(
    method: str, template: str, successor: str
) -> None:
    decision = decide(method, _policy(template), require_for_legacy=True)

    assert decision.required is True
    assert decision.successor == successor
    assert decision.deprecated is True
    headers = deprecation_headers(decision)
    assert headers["Deprecation"] == "true"
    assert headers["Sunset"].endswith("GMT")
    # A templated successor cannot be a Link target; it stays in the table.
    if "{" not in successor:
        assert headers["Link"] == f'<{successor}>; rel="successor-version"'
    else:
        assert "Link" not in headers


@pytest.mark.parametrize(("method", "template", "reason"), IDEMPOTENT_CONTROLS)
def test_idempotent_controls_are_exempt_with_a_reason(
    method: str, template: str, reason: str
) -> None:
    decision = decide(method, _policy(template), require_for_legacy=True)

    assert decision.required is False
    # Exempt is a decision, not an omission: the reason is recorded.
    assert decision.reason == f"idempotent control: {reason}"
    assert decision.deprecated is False
    assert deprecation_headers(decision) == {}


def test_a_route_is_never_both_lists() -> None:
    fact_routes = {(method, template) for method, template, _ in FACT_MUTATIONS}
    control_routes = {(method, template) for method, template, _ in IDEMPOTENT_CONTROLS}

    assert fact_routes & control_routes == set()


def test_local_development_may_relax_the_requirement() -> None:
    decision = decide("POST", "/api/v1/cases", require_for_legacy=False)

    # Relaxed requirement, but the route is still deprecated: the removal date
    # does not depend on the deployment's key policy.
    assert decision.required is False
    assert decision.deprecated is True


def test_workbench_mutations_are_always_required_and_not_deprecated() -> None:
    decision = decide("POST", "/api/v1/workbench/projects", require_for_legacy=False)

    assert decision.required is True
    assert decision.deprecated is False
    assert deprecation_headers(decision) == {}


def test_reads_and_unknown_paths_never_require_a_key() -> None:
    assert decide("GET", "/api/v1/cases", require_for_legacy=True).required is False
    assert decide("GET", "/api/v1/health", require_for_legacy=True).required is False
    assert decide("POST", "/api/v1/not-a-route", require_for_legacy=True).required is False


def _served_routes(routes: list[object]) -> set[tuple[str, str]]:
    """Collect (method, path) pairs, descending into included routers."""

    served: set[tuple[str, str]] = set()
    for route in routes:
        # This FastAPI version wraps an included router instead of flattening it,
        # so descend through the wrapper to reach the declared routes.
        original = getattr(route, "original_router", None)
        if original is not None:
            served |= _served_routes(list(original.routes))
            continue
        nested = getattr(route, "routes", None)
        if nested:
            served |= _served_routes(list(nested))
            continue
        path = getattr(route, "path", None)
        if not path:
            continue
        for method in getattr(route, "methods", set()) or set():
            served.add((method, str(path)))
    return served


def test_the_policy_matches_the_routes_that_are_actually_served(
    settings_store: SettingsStore,
) -> None:
    """Guards against policy drift: every classified route must exist."""

    with TestClient(create_app(settings_store)) as client:
        served = _served_routes(list(client.app.routes))

    missing = [
        (method, template)
        for method, template, _ in (*FACT_MUTATIONS, *IDEMPOTENT_CONTROLS)
        if (method, template) not in served
    ]
    assert missing == []
    # Native Workbench mutations live in their own list; a typo there would
    # silently exempt a fact write from the key requirement.
    native_missing = [
        template for template in NATIVE_FACT_MUTATIONS if ("POST", template) not in served
    ]
    assert native_missing == []


def test_production_refuses_a_legacy_fact_mutation_without_a_key(
    settings_store: SettingsStore,
) -> None:
    strict = SettingsStore.load(
        settings_store.config_file,
        environ={"CAIRNRE_SERVER_REQUIRE_IDEMPOTENCY_KEY": "true"},
    )
    assert strict.get_server().require_idempotency_key is True
    app = create_app(strict)
    with TestClient(app) as client:
        refused = client.post("/api/v1/cases", json=CASE_BODY)
        accepted = client.post(
            "/api/v1/cases",
            headers={"Idempotency-Key": uuid4().hex},
            json=CASE_BODY,
        )

    assert refused.status_code == 400
    assert refused.json()["error"]["code"] == "idempotency.key_required"
    # The refusal still carries the removal date, so a client learns to migrate.
    assert refused.headers["deprecation"] == "true"
    assert refused.headers["sunset"].endswith("GMT")
    assert accepted.status_code == 201, accepted.text
    assert accepted.headers["link"] == '</api/v1/workbench/projects>; rel="successor-version"'


def test_the_same_key_does_not_create_a_second_case(settings_store: SettingsStore) -> None:
    strict = SettingsStore.load(
        settings_store.config_file,
        environ={"CAIRNRE_SERVER_REQUIRE_IDEMPOTENCY_KEY": "true"},
    )
    app = create_app(strict)
    key = uuid4().hex
    with TestClient(app) as client:
        first = client.post("/api/v1/cases", headers={"Idempotency-Key": key}, json=CASE_BODY)
        second = client.post("/api/v1/cases", headers={"Idempotency-Key": key}, json=CASE_BODY)
        cases = client.get("/api/v1/cases").json()

    assert first.status_code == 201, first.text
    assert second.status_code == 201
    # A replay returns the recorded outcome instead of creating another case.
    assert second.json()["id"] == first.json()["id"]
    assert len(cases) == 1


def test_a_volunteered_key_still_protects_an_exempt_control(
    settings_store: SettingsStore,
) -> None:
    """An exempt route is not an unprotected one."""

    app = create_app(settings_store)
    key = uuid4().hex
    with TestClient(app) as client:
        case = client.post(
            "/api/v1/cases", json={"name": "Volunteered", "scope": "Local CTF sample"}
        ).json()
        task = client.post(f"/api/v1/cases/{case['id']}/tasks", json={"goal": "Cancel me"}).json()
        first = client.post(f"/api/v1/tasks/{task['id']}/cancel", headers={"Idempotency-Key": key})
        second = client.post(f"/api/v1/tasks/{task['id']}/cancel", headers={"Idempotency-Key": key})

    # No key is required for a control transition, but when one is offered the
    # second call is answered from the recording rather than re-executed.
    assert first.status_code == 200, first.text
    assert second.status_code == 200
    assert second.json() == first.json()
    assert first.json()["status"] == "cancelled"


def test_workbench_responses_carry_no_deprecation(settings_store: SettingsStore) -> None:
    with TestClient(create_app(settings_store)) as client:
        response = client.post(
            "/api/v1/workbench/projects",
            headers={"Idempotency-Key": uuid4().hex},
            json={"name": "P", "description": "d", "environment": "production"},
        )

    assert response.status_code == 201
    assert "deprecation" not in response.headers
    assert "sunset" not in response.headers


def test_the_removal_plan_names_a_date_and_a_release() -> None:
    # No indefinite grace: the policy states when the routes stop being served.
    assert SUNSET_DATE.year == 2027
    assert SUNSET_RELEASE
