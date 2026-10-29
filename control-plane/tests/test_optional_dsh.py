import os
import subprocess
import sys
from pathlib import Path


def test_core_app_imports_without_optional_dsh() -> None:
    root = Path(__file__).resolve().parents[1]
    environment = dict(os.environ)
    environment["PYTHONPATH"] = str(root / "src")
    script = "\n".join(
        [
            "import sys",
            'sys.modules["deepseek_harness"] = None',
            'sys.modules["deepseek_harness.errors"] = None',
            "import cobble.app",
            'print("ok")',
        ]
    )
    completed = subprocess.run(
        [sys.executable, "-c", script],
        cwd=root,
        env=environment,
        capture_output=True,
        text=True,
        check=False,
        timeout=30,
    )
    assert completed.returncode == 0, completed.stderr
    assert completed.stdout.strip() == "ok"
