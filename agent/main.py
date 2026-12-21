"""Thin MaaFramework 6.0 AgentServer IPC entrypoint for MXU / MFAAvalonia / MaaPiCli."""

from __future__ import annotations

import os
import sys
from pathlib import Path

_REPO_ROOT = Path(__file__).resolve().parents[1]
_SRC_DIR = _REPO_ROOT / "src"
_MAAFW_DIR = _REPO_ROOT / "maafw"
if _MAAFW_DIR.is_dir():
    os.environ.setdefault("MAAFW_BINARY_PATH", str(_MAAFW_DIR))
if str(_SRC_DIR) not in sys.path:
    sys.path.insert(0, str(_SRC_DIR))


def main(argv: list[str] | None = None) -> int:
    from maasp.host import run_agent_server

    args = sys.argv[1:] if argv is None else list(argv)
    if not args:
        print("Usage: python agent/main.py <socket_id>", file=sys.stderr)
        return 2
    return run_agent_server(args[-1])


if __name__ == "__main__":
    raise SystemExit(main())
