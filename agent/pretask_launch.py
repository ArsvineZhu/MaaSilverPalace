"""Thin PI v2.7+ pretask launcher entrypoint delegating to maasp.host.run_pretask_launch."""

from __future__ import annotations

import argparse
import json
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
    from maasp.host import run_pretask_launch

    parser = argparse.ArgumentParser(description="PI v2.7+ SilverPalace pretask launcher.")
    parser.add_argument("--mode", choices=("check", "client", "launcher"), default="check")
    parser.add_argument("--path", type=Path, default=None)
    parser.add_argument("--dry-run", action="store_true")
    parser.add_argument("--json", action="store_true", dest="as_json")
    args = parser.parse_args(argv)

    result = run_pretask_launch(
        mode=args.mode,
        explicit_path=args.path,
        dry_run=bool(args.dry_run),
    )
    if args.as_json:
        print(json.dumps(result, indent=2, ensure_ascii=False))
    elif result.get("ok"):
        print(
            f"pretask[{result['mode']}]: elevated={result['elevated']} "
            f"launched={result['launched']} client={result['client_path']}"
        )
    else:
        print(f"pretask[{result['mode']}] failed: {result.get('error')}", file=sys.stderr)
    return 0 if result.get("ok") else 1


if __name__ == "__main__":
    raise SystemExit(main())
