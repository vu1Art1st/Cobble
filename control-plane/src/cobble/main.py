"""Local control-plane process entry point."""

import argparse
from collections.abc import Sequence

import uvicorn
from fastapi import FastAPI

from cobble.app import create_app
from cobble.settings import SettingsStore


def main(argv: Sequence[str] | None = None) -> None:
    """Run uvicorn with validated local settings."""

    arguments = _build_parser().parse_args(argv)
    store = SettingsStore.load()
    server = store.get_server()
    application: FastAPI | str = "cobble.app:app" if arguments.reload else create_app(store)
    uvicorn.run(
        application,
        host=server.host,
        port=server.port,
        log_level=server.log_level,
        access_log=server.access_log,
        reload=arguments.reload,
    )


def _build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="Run the CairnRE local control plane")
    parser.add_argument(
        "--reload",
        action="store_true",
        help="Reload when Python source files change",
    )
    return parser


if __name__ == "__main__":
    main()
