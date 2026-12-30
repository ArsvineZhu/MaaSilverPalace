"""对外契约校验：PI v2 Schema、CHANGELOG 与 maa-tools check。"""

from __future__ import annotations

import os
import shutil
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from tools.verify.runner import CheckResult, is_ci, run_cmd, toolchain_env


def _resolve_maa_tools_cmd(root: Path, env: dict[str, str]) -> list[str] | None:
    """优先使用本地 node_modules 内的 maa-tools，其次回退 pnpm run check。"""
    bin_dir = root / "node_modules" / ".bin"
    candidates = (
        [bin_dir / "maa-tools.cmd", bin_dir / "maa-tools"] if os.name == "nt" else [bin_dir / "maa-tools"]
    )
    for exe in candidates:
        if exe.is_file():
            return [str(exe), "check"]
    if shutil.which("pnpm", path=env.get("PATH")) and (root / "node_modules").is_dir():
        return ["pnpm", "run", "check"]
    if shutil.which("npm", path=env.get("PATH")) and (root / "node_modules").is_dir():
        return ["npm", "run", "check"]
    return None


def _check_maa_tools(root: Path) -> CheckResult:
    """执行 maa-tools check 静态检查（CI 强制执行，本地缺依赖时给出明确提示）。"""
    env = toolchain_env(root)
    cmd = _resolve_maa_tools_cmd(root, env)
    if cmd is None:
        msg = (
            "未检测到本地 node_modules/.bin/maa-tools 或 pnpm（请执行 pnpm install 后启用）；"
            "CI 环境会强制执行 maa-tools check。"
        )
        return CheckResult("contracts/maa-tools", 1 if is_ci() else 0, 0.0, msg)
    return run_cmd("contracts/maa-tools", cmd, cwd=root, env=env)


def run_contracts(root: Path) -> list[CheckResult]:
    """并发运行 PI v2 Schema、CHANGELOG、发布包布局与 maa-tools check。"""
    py = sys.executable
    with ThreadPoolExecutor(max_workers=4) as pool:
        piv2_fut = pool.submit(
            run_cmd,
            "contracts/piv2-schema",
            [py, "tools/validate_schema.py", "--quiet"],
            root,
        )
        changelog_fut = pool.submit(
            run_cmd,
            "contracts/changelog",
            [py, "scripts/render_release_notes.py", "--check-changelog"],
            root,
        )
        release_fut = pool.submit(
            run_cmd,
            "contracts/release-layout",
            [py, "-m", "unittest", "discover", "-s", "tests/unit/release"],
            root,
        )
        maa_fut = pool.submit(_check_maa_tools, root)
        return [piv2_fut.result(), changelog_fut.result(), release_fut.result(), maa_fut.result()]
