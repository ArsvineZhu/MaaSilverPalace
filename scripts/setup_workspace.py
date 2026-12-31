"""Prepare a local hot-reload GUI workspace (default: install/) for MaaSilverPalace."""

from __future__ import annotations

import argparse
import json
import os
import platform
import shutil
import stat
import subprocess
import sys
import tarfile
import urllib.parse
import urllib.request
import zipfile
from pathlib import Path
from typing import cast

from scripts.bundle_release import (
    DEFAULT_CACHE_DIR,
    MAAFW_TAG,
    MXU_TAG,
    ROOT,
    TARGETS,
    USER_AGENT,
    PlatformID,
    TargetSpec,
    _compile_go_binaries,
    _extract_zip_filtered,
    _mirror_urls,
    _ocr_urls,
    install_mxu,
)

DEFAULT_WORKSPACE_DIR = ROOT / "install"
VERSION_FILE_NAME = "version.json"
MIN_OCR_BYTES = 512 * 1024


def _detect_platform() -> PlatformID:
    sys_name = platform.system().lower()
    machine = platform.machine().lower()
    if sys_name == "windows" and machine in ("amd64", "x86_64"):
        return "win-x86_64"
    if sys_name == "linux" and machine in ("amd64", "x86_64"):
        return "linux-x86_64"
    if sys_name == "darwin" and machine in ("arm64", "aarch64"):
        return "macos-arm64"
    raise RuntimeError(f"不支持的本机平台: {sys_name}/{machine}")


def _is_dir_link(path: Path) -> bool:
    if path.is_symlink():
        return True
    if platform.system() != "Windows":
        return False
    if path.is_junction():
        return True
    try:
        attrs = int(getattr(path.lstat(), "st_file_attributes", 0))
    except OSError:
        return False
    reparse_point = getattr(stat, "FILE_ATTRIBUTE_REPARSE_POINT", 0x400)
    return bool(attrs & reparse_point)


def _remove_path(path: Path) -> None:
    if path.is_symlink():
        path.unlink(missing_ok=True)
    elif _is_dir_link(path):
        # Windows Junction 必须用 rmdir() 移除，严禁对其调用 shutil.rmtree()
        path.rmdir()
    elif path.is_dir():
        shutil.rmtree(path)
    elif path.exists():
        path.unlink()


def _link_dir(src: Path, dst: Path) -> None:
    if dst.exists() or dst.is_symlink() or _is_dir_link(dst):
        if _is_dir_link(dst):
            try:
                if dst.resolve() == src.resolve():
                    return
            except OSError:
                pass
        _remove_path(dst)
    dst.parent.mkdir(parents=True, exist_ok=True)
    if platform.system() == "Windows":
        proc = subprocess.run(
            ["cmd", "/c", "mklink", "/J", str(dst), str(src)],
            capture_output=True,
            text=True,
            encoding="utf-8",
            errors="replace",
            check=False,
        )
        if proc.returncode != 0:
            raise RuntimeError(f"创建目录 Junction 失败 ({dst} -> {src}): {proc.stderr.strip()}")
    else:
        dst.symlink_to(src, target_is_directory=True)


def _link_file(src: Path, dst: Path) -> None:
    dst.parent.mkdir(parents=True, exist_ok=True)
    if dst.exists() or dst.is_symlink():
        try:
            if dst.samefile(src):
                return
        except OSError:
            pass
        dst.unlink()
    try:
        os.link(src, dst)
    except OSError:
        shutil.copy2(src, dst)


def _read_state(path: Path) -> dict[str, str]:
    if not path.is_file():
        return {}
    try:
        raw = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return {}
    if not isinstance(raw, dict):
        return {}
    return {str(k): str(v) for k, v in raw.items()}


def _write_state(path: Path, state: dict[str, str]) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(state, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")


def _mxu_present(workspace: Path, target: TargetSpec) -> bool:
    return (workspace / f"MaaSilverPalace{target.exe_ext}").is_file()


def _maafw_present(workspace: Path, target: TargetSpec) -> bool:
    lib_name = {
        "windows": "MaaFramework.dll",
        "linux": "libMaaFramework.so",
        "darwin": "libMaaFramework.dylib",
    }[target.goos]
    return (workspace / "maafw" / lib_name).is_file()


def _resolve_urls(upstream: str, *, no_mirror: bool) -> list[str]:
    return [upstream] if no_mirror else _mirror_urls(upstream)


def _is_valid_archive(path: Path) -> bool:
    if not path.is_file() or path.stat().st_size == 0:
        return False
    lower = path.name.lower()
    if lower.endswith((".tar.gz", ".tgz")):
        return tarfile.is_tarfile(path)
    return zipfile.is_zipfile(path)


def _download_via_curl(curl_bin: str, url: str, part: Path) -> None:
    proc = subprocess.run(
        [
            curl_bin,
            "-fsSL",
            "--connect-timeout",
            "15",
            "--speed-time",
            "20",
            "--speed-limit",
            "1024",
            "--retry",
            "2",
            "--retry-delay",
            "1",
            "-A",
            USER_AGENT,
            "-o",
            str(part),
            url,
        ],
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        check=False,
    )
    if proc.returncode != 0:
        raise OSError(proc.stderr.strip() or f"curl exit {proc.returncode}")


def _download_via_urllib(url: str, host: str, dest_name: str, part: Path) -> int:
    chunk_size = 256 * 1024
    progress_step = 10 * 1024 * 1024
    req = urllib.request.Request(url, headers={"User-Agent": USER_AGENT})
    written = 0
    next_report = progress_step
    with urllib.request.urlopen(req, timeout=60) as resp, part.open("wb") as out:
        raw_len = resp.headers.get("Content-Length", "").strip()
        expected = int(raw_len) if raw_len.isdigit() else None
        while chunk := resp.read(chunk_size):
            out.write(chunk)
            written += len(chunk)
            if written >= next_report:
                if expected:
                    print(
                        f"  [{host}] {dest_name}: {written / 1048576:.1f} / {expected / 1048576:.1f} MB",
                        flush=True,
                    )
                else:
                    print(f"  [{host}] {dest_name}: {written / 1048576:.1f} MB", flush=True)
                next_report += progress_step
    if expected is not None and written != expected:
        raise OSError(f"响应截断 ({written}/{expected} 字节)")
    return written


def _download_checked(urls: list[str], dest: Path, *, verify_archive: bool = True) -> Path:
    if dest.is_file() and dest.stat().st_size > 0:
        if not verify_archive or _is_valid_archive(dest):
            return dest
        print(f"[cache] 检测到损坏或不完整的缓存文件，已删除：{dest.name}", flush=True)
        dest.unlink(missing_ok=True)

    dest.parent.mkdir(parents=True, exist_ok=True)
    part = dest.with_suffix(dest.suffix + ".part")
    curl_bin = shutil.which("curl.exe") or shutil.which("curl")
    errors: list[str] = []

    for url in urls:
        host = urllib.parse.urlsplit(url).netloc or url
        try:
            if curl_bin:
                print(f"  [{host}] 正在下载 {dest.name} (curl) ...", flush=True)
                _download_via_curl(curl_bin, url, part)
                written = part.stat().st_size if part.is_file() else 0
                if written <= 0:
                    raise OSError("下载文件为空")
            else:
                written = _download_via_urllib(url, host, dest.name, part)
            if verify_archive and not _is_valid_archive(part):
                raise OSError("压缩包完整性校验失败")
            part.replace(dest)
            print(f"  [{host}] {dest.name}: 完成 ({written / 1048576:.1f} MB)", flush=True)
            return dest
        except Exception as exc:
            part.unlink(missing_ok=True)
            errors.append(f"{host}: {exc}")
            print(f"  [retry] {host} 失败：{exc}", flush=True)

    detail = "\n  - ".join(errors) if errors else "无可用下载源"
    raise RuntimeError(f"下载 {dest.name} 失败：\n  - {detail}")


def _ensure_mxu(
    workspace: Path,
    target: TargetSpec,
    cache_dir: Path,
    state: dict[str, str],
    *,
    force: bool,
    no_mirror: bool,
) -> bool:
    entry = f"MaaSilverPalace{target.exe_ext}"
    if (
        not force
        and state.get("mxu_tag") == MXU_TAG
        and state.get("mxu_entry") == entry
        and _mxu_present(workspace, target)
    ):
        print(f"[skip] MXU {MXU_TAG} 已就绪。")
        return False
    upstream = f"https://github.com/MaaXYZ/MXU/releases/download/{MXU_TAG}/{target.mxu_asset}"
    print(f"[mxu] 准备 {target.mxu_asset} ...", flush=True)
    archive = _download_checked(_resolve_urls(upstream, no_mirror=no_mirror), cache_dir / target.mxu_asset)
    install_mxu(archive, workspace, target, ROOT, cache_dir, no_mirror=no_mirror)
    if state.get("mxu_tag") and not state.get("mxu_entry"):
        for old in ("mxu.exe", "mxu", "mxu.app"):
            path = workspace / old
            if path.is_file():
                path.unlink()
            elif path.is_dir() and old == "mxu.app":
                _remove_path(path)
    state["mxu_tag"] = MXU_TAG
    state["mxu_entry"] = entry
    print(f"[mxu] 已解压至 {workspace}")
    return True


def _ensure_maafw(
    root: Path,
    workspace: Path,
    target: TargetSpec,
    cache_dir: Path,
    state: dict[str, str],
    *,
    force: bool,
    no_mirror: bool,
) -> bool:
    if not force and state.get("maafw_tag") == MAAFW_TAG and _maafw_present(workspace, target):
        print(f"[skip] MaaFramework {MAAFW_TAG} 已就绪。")
        return False
    local_maafw = root.parent / ".toolchains" / f"maafw-{target.platform_id}"
    dest = root / "deps" / target.platform_id / "bin"
    if local_maafw.is_dir():
        print(f"[maafw] 复用本地工具链 {local_maafw}")
        shutil.copytree(local_maafw, dest, dirs_exist_ok=True)
    else:
        upstream = (
            f"https://github.com/MaaXYZ/MaaFramework/releases/download/{MAAFW_TAG}/{target.maafw_asset}"
        )
        print(f"[maafw] 准备 {target.maafw_asset} ...", flush=True)
        archive = _download_checked(
            _resolve_urls(upstream, no_mirror=no_mirror), cache_dir / target.maafw_asset
        )
        _extract_zip_filtered(archive, dest, strip_prefix="bin/")
    _link_dir(dest, workspace / "maafw")
    state["maafw_tag"] = MAAFW_TAG
    print(f"[maafw] 已部署至 {dest}")
    return True


def _ensure_ocr_models(root: Path, cache_dir: Path, *, no_mirror: bool) -> None:
    ocr_dir = root / "assets" / "resource" / "base" / "model" / "ocr"
    ocr_dir.mkdir(parents=True, exist_ok=True)
    for model_file in ("det.onnx", "rec.onnx"):
        target_model = ocr_dir / model_file
        if target_model.is_file() and target_model.stat().st_size >= MIN_OCR_BYTES:
            continue
        urls = _ocr_urls(model_file)
        if no_mirror:
            urls = [
                u for u in urls if u.startswith(("https://raw.githubusercontent.com/", "https://github.com/"))
            ]
        print(f"[ocr] 下载缺失模型 {model_file} ...", flush=True)
        cached = _download_checked(urls, cache_dir / model_file, verify_archive=False)
        shutil.copy2(cached, target_model)


def _link_source_assets(root: Path, workspace: Path) -> None:
    for src_rel, dst_name in (
        ("assets/resource", "resource"),
        ("assets/resource_adb", "resource_adb"),
        ("assets/tasks", "tasks"),
        ("data", "data"),
    ):
        _link_dir(root / src_rel, workspace / dst_name)

    # locales/ 保持为真实目录并实体拷贝 logo.png（满足 MXU update_tray_icon「图标必须在应用目录内」的规范校验），
    # 仅将 locales/interface/ 挂接为目录链接以保留中英文文案热重载。
    locales_dir = workspace / "locales"
    if _is_dir_link(locales_dir):
        _remove_path(locales_dir)
    locales_dir.mkdir(parents=True, exist_ok=True)
    logo_src = root / "assets" / "locales" / "logo.png"
    if logo_src.is_file():
        shutil.copy2(logo_src, locales_dir / "logo.png")
    _link_dir(root / "assets" / "locales" / "interface", locales_dir / "interface")

    # config/ 保持为真实目录，防止 MXU 运行时写入 config/config.json 污染 Git 仓库
    cfg_dir = workspace / "config"
    if _is_dir_link(cfg_dir):
        _remove_path(cfg_dir)
    cfg_dir.mkdir(parents=True, exist_ok=True)
    # 实体拷贝 interface.json，避免后续写入 dev-local 版本号时通过硬链接污染源码树 assets/interface.json
    workspace_iface = workspace / "interface.json"
    if workspace_iface.is_symlink():
        workspace_iface.unlink(missing_ok=True)
    shutil.copy2(root / "assets" / "interface.json", workspace_iface)
    print(
        "[link] 已挂接 resource / resource_adb / tasks / data / locales/interface 目录链接，并同步 interface.json 与 logo.png。"
    )


def _build_go_runtime(root: Path, target: TargetSpec, version: str, workspace: Path) -> None:
    print(f"[build] 正在编译 Go 运行时 (version={version}, CGO_ENABLED=0) ...")
    try:
        _compile_go_binaries(root, target, version, workspace)
    except (PermissionError, subprocess.CalledProcessError) as exc:
        raise RuntimeError(
            "编译或写入二进制失败。若提示文件被占用，请先关闭正在运行的 MaaSilverPalace / MXU 窗口后重试。"
        ) from exc

    if workspace == DEFAULT_WORKSPACE_DIR:
        _link_dir(workspace / "agent", root / "assets" / "agent")
        _link_dir(workspace / "maafw", root / "assets" / "maafw")


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="一键装配 MaaSilverPalace 本地热开发 GUI 工作区。")
    parser.add_argument(
        "--dir", type=Path, default=DEFAULT_WORKSPACE_DIR, help="目标工作区目录（默认 install/）"
    )
    parser.add_argument("--update", action="store_true", help="强制重新安装/刷新 MXU 与 MaaFramework")
    parser.add_argument("--no-mirror", action="store_true", help="跳过国内镜像，直连 GitHub 源站")
    parser.add_argument("--version", default="dev-local", help="本地构建版本号（默认 dev-local）")
    parser.add_argument("--cache-dir", type=Path, default=DEFAULT_CACHE_DIR, help="下载缓存目录")
    parser.add_argument("--clean-cache", action="store_true", help="装配前清空下载缓存目录")
    parser.add_argument("--skip-build", action="store_true", help="跳过 Go 与 sp_native 二进制编译")
    parser.add_argument("--launch", action="store_true", help="装配完成后直接启动 MaaSilverPalace")
    args = parser.parse_args(argv)

    root = ROOT.resolve()
    workspace = cast("Path", args.dir).resolve()
    cache_dir = cast("Path", args.cache_dir).resolve()
    platform_id = _detect_platform()
    target = TARGETS[platform_id]

    if args.clean_cache and cache_dir.exists():
        shutil.rmtree(cache_dir)
        print(f"[cache] 已清空 {cache_dir}")

    workspace.mkdir(parents=True, exist_ok=True)
    state_path = workspace / VERSION_FILE_NAME
    state = _read_state(state_path)
    state_changed = False

    try:
        state_changed |= _ensure_mxu(
            workspace, target, cache_dir, state, force=bool(args.update), no_mirror=bool(args.no_mirror)
        )
        state_changed |= _ensure_maafw(
            root, workspace, target, cache_dir, state, force=bool(args.update), no_mirror=bool(args.no_mirror)
        )
        _ensure_ocr_models(root, cache_dir, no_mirror=bool(args.no_mirror))
        _link_source_assets(root, workspace)

        # Go 编译独立 Agent 与原生库。
        if not args.skip_build:
            _build_go_runtime(root, target, str(args.version), workspace)
            state["version"] = str(args.version)
            state_changed = True

        state["platform"] = platform_id
        if state_changed or not state_path.is_file():
            _write_state(state_path, state)
    except RuntimeError as exc:
        print(f"[error] {exc}", file=sys.stderr)
        return 1

    launcher = workspace / f"MaaSilverPalace{target.exe_ext}"
    print(f"\n[ready] 本地 GUI 工作区已就绪：{workspace}")
    print(f"        主程序路径：{launcher}")
    if target.goos == "windows":
        print("        提示：Windows 下请以管理员身份运行 MaaSilverPalace.exe。")

    if args.launch:
        if not launcher.is_file():
            print(f"[error] 未找到启动器：{launcher}", file=sys.stderr)
            return 1
        print("[launch] 正在启动 MaaSilverPalace ...")
        subprocess.Popen([str(launcher)], cwd=workspace)

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
