import pytest

from cobble.errors import ConfigurationError, InvalidRequestError
from cobble.settings import SettingsStore
from cobble.tools.frida_templates import FridaTemplateRegistry


def test_frida_template_registry_loads_allowlist(settings_store: SettingsStore) -> None:
    registry = FridaTemplateRegistry.load(settings_store.get_device())

    assert registry.template_ids == ("heartbeat", "java_smoke")
    assert "cobble.java_smoke" in registry.load_script("java_smoke")
    assert registry.root == settings_store.get_device().frida_templates_path


def test_frida_template_registry_rejects_unknown_template(
    settings_store: SettingsStore,
) -> None:
    registry = FridaTemplateRegistry.load(settings_store.get_device())

    with pytest.raises(InvalidRequestError) as raised:
        registry.load_script("arbitrary")

    assert raised.value.code == "frida.template_unknown"


def test_frida_template_registry_rejects_tampered_script(
    settings_store: SettingsStore,
) -> None:
    template = settings_store.get_device().frida_templates_path / "java_smoke.js"
    template.write_text(f"{template.read_text(encoding='utf-8')}\n// tampered\n", encoding="utf-8")

    with pytest.raises(ConfigurationError) as raised:
        FridaTemplateRegistry.load(settings_store.get_device())

    assert "checksum" in raised.value.message
