"""三平台交叉编译、原生库构建与 Go 单元/竞态/集成测试执行器。"""

from __future__ import annotations

import os
import shutil
import sys
import tempfile
from pathlib import Path

from tools.verify.runner import CheckResult, CmdSpec, run_cmd, run_parallel_cmds, toolchain_env


def _check_cross_builds(root: Path) -> list[CheckResult]:
    targets = (
        ("linux", "amd64", ""),
        ("windows", "amd64", ".exe"),
        ("darwin", "arm64", ""),
    )
    with tempfile.TemporaryDirectory(prefix="maasp-build-") as tmp:
        tmp_dir = Path(tmp)
        specs: list[CmdSpec] = []
        for goos, goarch, ext in targets:
            out_maasp = tmp_dir / f"maasp-{goos}-{goarch}{ext}"
            out_setup = tmp_dir / f"setup-{goos}-{goarch}{ext}"
            env = {"GOOS": goos, "GOARCH": goarch, "CGO_ENABLED": "0"}
            specs.append(
                (
                    f"build/maasp-{goos}-{goarch}",
                    ["go", "build", "-trimpath", "-o", str(out_maasp), "./cmd/maasp"],
                    env,
                )
            )
            specs.append(
                (
                    f"build/setup-{goos}-{goarch}",
                    ["go", "build", "-trimpath", "-o", str(out_setup), "./cmd/setup"],
                    env,
                )
            )
        return run_parallel_cmds(specs, root, max_workers=4)


def run_build(root: Path) -> list[CheckResult]:
    """执行三平台 Go 交叉编译与 sp_native C++20 动态库编译校验。"""
    out = _check_cross_builds(root)
    if (root / "scripts" / "build_sp_native.py").is_file():
        with tempfile.TemporaryDirectory(prefix="maasp-native-") as ntmp:
            out.append(
                run_cmd(
                    "build/sp-native",
                    [sys.executable, "scripts/build_sp_native.py", "--out-dir", ntmp],
                    cwd=root,
                )
            )
    return out


def _run_race_tests(root: Path) -> CheckResult:
    """检测到 C 编译器且未显式禁用 CGO 时运行 go test -race -short ./...。"""
    if os.environ.get("MAASP_SKIP_RACE", "").lower() in {"1", "true"}:
        return CheckResult("tests/go-test-race", 0, 0.0, "已通过 MAASP_SKIP_RACE=1 跳过竞态检测。")
    env = toolchain_env(root)
    has_cc = bool(shutil.which("gcc", path=env.get("PATH")) or shutil.which("clang", path=env.get("PATH")))
    if not has_cc:
        return CheckResult(
            "tests/go-test-race",
            0,
            0.0,
            "未检测到 gcc/clang，已跳过本地 -race 竞态检测（CI 会强制执行）。",
        )
    return run_cmd(
        "tests/go-test-race",
        ["go", "test", "-race", "-short", "./..."],
        cwd=root,
        env={"CGO_ENABLED": "1", "MAASP_DISABLE_OS_INPUT": "1"},
    )


def run_tests(root: Path, *, fast: bool) -> list[CheckResult]:
    """运行快速单测或全量测试（含 -race 竞态检测）。"""
    pre: list[CheckResult] = []
    native_dir = root / "native" / "build"
    has_lib = any(
        (native_dir / name).is_file() for name in ("sp_native.dll", "libsp_native.so", "libsp_native.dylib")
    )
    if not has_lib and (root / "scripts" / "build_sp_native.py").is_file():
        built_res = run_cmd(
            "build/sp-native-pretest",
            [sys.executable, "scripts/build_sp_native.py"],
            cwd=root,
        )
        pre.append(built_res)
        if built_res.exit_code != 0:
            return pre

    if fast:
        return [
            *pre,
            run_cmd(
                "tests/go-test-short",
                ["go", "test", "-short", "./..."],
                cwd=root,
                env={"MAASP_DISABLE_OS_INPUT": "1"},
            ),
        ]

    return [
        *pre,
        run_cmd(
            "tests/go-test",
            ["go", "test", "-count=1", "./..."],
            cwd=root,
            env={"MAASP_DISABLE_OS_INPUT": "1"},
        ),
        _run_race_tests(root),
    ]
