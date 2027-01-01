"""Build pure-Go multi-OS portable & online release archives for MaaSilverPalace (zero embedded Python)."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import shutil
import subprocess
import tarfile
import tempfile
import urllib.request
import zipfile
from dataclasses import dataclass
from datetime import UTC, datetime, timedelta, timezone
from pathlib import Path
from typing import Literal, cast

ROOT = Path(__file__).resolve().parents[1]
DEFAULT_RELEASE_DIR = ROOT / "dist" / "release"
DEFAULT_CACHE_DIR = ROOT / ".cache"
MXU_TAG = "v2.13.1"
RCEDIT_TAG = "v2.0.0"
MAAFW_TAG = "v6.0.0"
OCR_COMMIT = "dabcd4681ac990dc4361de26416d986abd80e4aa"
USER_AGENT = (
    "Mozilla/5.0 (Windows NT 10.0; Win64; x64) "
    "AppleWebKit/537.36 (KHTML, like Gecko) "
    "Chrome/159.0.0.0 "
    "Safari/537.36"
)

PlatformID = Literal["win-x86_64", "linux-x86_64", "macos-arm64"]
BundleMode = Literal["full", "online", "both"]


@dataclass(frozen=True, slots=True)
class TargetSpec:
    platform_id: PlatformID
    goos: str
    goarch: str
    exe_ext: str
    mxu_asset: str
    maafw_asset: str


TARGETS: dict[PlatformID, TargetSpec] = {
    "win-x86_64": TargetSpec(
        platform_id="win-x86_64",
        goos="windows",
        goarch="amd64",
        exe_ext=".exe",
        mxu_asset=f"MXU-win-x86_64-{MXU_TAG}.zip",
        maafw_asset=f"MAA-win-x86_64-{MAAFW_TAG}.zip",
    ),
    "linux-x86_64": TargetSpec(
        platform_id="linux-x86_64",
        goos="linux",
        goarch="amd64",
        exe_ext="",
        mxu_asset=f"MXU-linux-x86_64-{MXU_TAG}.tar.gz",
        maafw_asset=f"MAA-linux-x86_64-{MAAFW_TAG}.zip",
    ),
    "macos-arm64": TargetSpec(
        platform_id="macos-arm64",
        goos="darwin",
        goarch="arm64",
        exe_ext="",
        mxu_asset=f"MXU-macos-aarch64-{MXU_TAG}.tar.gz",
        maafw_asset=f"MAA-macos-aarch64-{MAAFW_TAG}.zip",
    ),
}


def _mirror_urls(upstream: str) -> list[str]:
    return [
        f"https://gh-proxy.org/{upstream}",
        f"https://ghfast.top/{upstream}",
        f"https://gh-proxy.com/{upstream}",
        upstream,
    ]


def _ocr_urls(filename: str) -> list[str]:
    raw = (
        f"https://raw.githubusercontent.com/MaaXYZ/MaaCommonAssets/{OCR_COMMIT}/OCR/ppocr_v6/small/{filename}"
    )
    urls = _mirror_urls(raw)
    if filename == "det.onnx":
        urls.insert(
            0,
            f"https://cdn.jsdelivr.net/gh/MaaXYZ/MaaCommonAssets@{OCR_COMMIT}/OCR/ppocr_v6/small/{filename}",
        )
    return urls


def _toolchain_env(root: Path) -> dict[str, str]:
    env = {**os.environ, "CGO_ENABLED": "0"}
    candidates = [
        root / ".toolchains" / "go" / "bin",
        root.parent / ".toolchains" / "go" / "bin",
    ]
    found = [str(p) for p in candidates if p.is_dir()]
    if found:
        env["PATH"] = os.pathsep.join([*found, env.get("PATH", "")])
    return env


def _sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as fh:
        while chunk := fh.read(1024 * 1024):
            digest.update(chunk)
    return digest.hexdigest()


def _download_first(urls: list[str], dest: Path) -> Path:
    if dest.is_file() and dest.stat().st_size > 0:
        return dest
    ordered_urls = urls
    if os.environ.get("GITHUB_ACTIONS") == "true":
        direct = [
            u for u in urls if u.startswith(("https://github.com/", "https://raw.githubusercontent.com/"))
        ]
        mirrors = [u for u in urls if u not in direct]
        ordered_urls = [*direct, *mirrors]
    dest.parent.mkdir(parents=True, exist_ok=True)
    part = dest.with_suffix(dest.suffix + ".part")
    last_err: Exception | None = None
    for url in ordered_urls:
        try:
            req = urllib.request.Request(url, headers={"User-Agent": USER_AGENT})
            with urllib.request.urlopen(req, timeout=90) as resp, part.open("wb") as out:
                raw_len = resp.headers.get("Content-Length", "").strip()
                expected = int(raw_len) if raw_len.isdigit() else None
                shutil.copyfileobj(resp, out)
            if expected is not None:
                actual = part.stat().st_size
                if actual != expected:
                    raise OSError(f"truncated download: got {actual} of {expected} bytes")
            part.replace(dest)
            return dest
        except Exception as exc:
            last_err = exc
            part.unlink(missing_ok=True)
    raise RuntimeError(f"Failed downloading {dest.name}: {last_err}")


def _extract_zip_filtered(
    zip_path: Path,
    dst_dir: Path,
    *,
    strip_prefix: str = "",
    exclude_names: frozenset[str] = frozenset(),
) -> None:
    dst_dir.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(zip_path) as zf:
        for info in zf.infolist():
            name = info.filename.replace("\\", "/")
            if "MaaNode" in name or name.lower().endswith(".pdb") or name.endswith("/"):
                continue
            if strip_prefix:
                if name.startswith(strip_prefix):
                    name = name[len(strip_prefix) :]
                elif name.startswith("share/MaaAgentBinary"):
                    name = name[len("share/") :]
                else:
                    continue
            if not name or name in exclude_names:
                continue
            out_path = (dst_dir / name).resolve()
            if not str(out_path).startswith(str(dst_dir.resolve())):
                raise ValueError(f"Unsafe zip member: {info.filename}")
            out_path.parent.mkdir(parents=True, exist_ok=True)
            with zf.open(info) as src, out_path.open("wb") as dst:
                shutil.copyfileobj(src, dst)
            if os.name != "nt" and out_path.suffix in ("", ".so", ".dylib"):
                out_path.chmod(0o755)


def _extract_tar_filtered(
    tar_path: Path,
    dst_dir: Path,
    *,
    strip_prefix: str = "",
    exclude_names: frozenset[str] = frozenset(),
) -> None:
    dst_dir.mkdir(parents=True, exist_ok=True)
    with tarfile.open(tar_path, "r:gz") as tf:
        for member in tf.getmembers():
            if not member.isfile():
                continue
            name = member.name.replace("\\", "/")
            while name.startswith("./"):
                name = name[2:]
            if "MaaNode" in name or name.lower().endswith(".pdb") or name.endswith("/"):
                continue
            if strip_prefix:
                if name.startswith(strip_prefix):
                    name = name[len(strip_prefix) :]
                elif name.startswith("share/MaaAgentBinary"):
                    name = name[len("share/") :]
                else:
                    continue
            if not name or name in exclude_names:
                continue
            out_path = (dst_dir / name).resolve()
            if not str(out_path).startswith(str(dst_dir.resolve())):
                raise ValueError(f"Unsafe tar member: {member.name}")
            src = tf.extractfile(member)
            if src is None:
                continue
            out_path.parent.mkdir(parents=True, exist_ok=True)
            with src, out_path.open("wb") as dst:
                shutil.copyfileobj(src, dst)
            if os.name != "nt" and out_path.suffix in ("", ".so", ".dylib"):
                out_path.chmod(0o755)


def _extract_archive_filtered(
    archive_path: Path,
    dst_dir: Path,
    *,
    strip_prefix: str = "",
    exclude_names: frozenset[str] = frozenset(),
) -> None:
    lower = archive_path.name.lower()
    if lower.endswith((".tar.gz", ".tgz")):
        _extract_tar_filtered(archive_path, dst_dir, strip_prefix=strip_prefix, exclude_names=exclude_names)
    else:
        _extract_zip_filtered(archive_path, dst_dir, strip_prefix=strip_prefix, exclude_names=exclude_names)


def _compile_go_binaries(
    root: Path,
    target: TargetSpec,
    version: str,
    stage_root: Path,
    *,
    prebuilt_native_dir: Path | None = None,
) -> None:
    env = {
        **_toolchain_env(root),
        "GOOS": target.goos,
        "GOARCH": target.goarch,
        "CGO_ENABLED": "0",
    }
    go_bin = shutil.which("go", path=env.get("PATH")) or "go"
    ldflags = f"-s -w -X github.com/ArsvineZhu/MaaSilverPalace/internal/contract.Build={version}"

    agent_out = stage_root / "agent" / f"maasp{target.exe_ext}"
    agent_out.parent.mkdir(parents=True, exist_ok=True)

    subprocess.run(
        [go_bin, "build", "-trimpath", f"-ldflags={ldflags}", "-o", str(agent_out), "./cmd/maasp"],
        cwd=root,
        env=env,
        check=True,
    )
    if os.name != "nt":
        agent_out.chmod(0o755)

    from tools.validate_schema import load_jsonc

    iface_doc = load_jsonc(root / "assets" / "interface.json")
    iface_doc["version"] = version
    stage_iface = stage_root / "interface.json"
    # Unlink before writing so a hard-linked file can never mutate assets/interface.json in place.
    stage_iface.unlink(missing_ok=True)
    stage_iface.write_text(
        json.dumps(iface_doc, indent=2, ensure_ascii=False) + "\n",
        encoding="utf-8",
    )
    host_os = (
        "windows" if os.name == "nt" else ("darwin" if os.uname().sysname.lower() == "darwin" else "linux")
    )
    lib_name = {"windows": "sp_native.dll", "darwin": "libsp_native.dylib", "linux": "libsp_native.so"}[
        target.goos
    ]
    native_src: Path | None = None
    if prebuilt_native_dir is not None:
        candidate = prebuilt_native_dir / target.platform_id / lib_name
        if candidate.is_file():
            native_src = candidate
    if native_src is None and target.goos != host_os:
        candidate = root / "native" / "prebuilt" / target.platform_id / lib_name
        if candidate.is_file():
            native_src = candidate
    if native_src is None and target.goos == host_os and (root / "scripts" / "build_sp_native.py").is_file():
        import sys as _sys

        subprocess.run([_sys.executable, str(root / "scripts" / "build_sp_native.py")], cwd=root, check=True)
        built_native = root / "native" / "build" / lib_name
        if built_native.is_file():
            native_src = built_native
    if native_src is not None:
        shutil.copy2(native_src, stage_root / "agent" / lib_name)


def _copy_project_payload(root: Path, stage_root: Path, *, include_ocr_onnx: bool) -> None:
    for rel in (
        "LICENSE",
        "THIRD_PARTY_NOTICES.md",
        "CHANGELOG.md",
        "SECURITY.md",
        "TERMS_OF_SERVICE.md",
    ):
        src = root / rel
        if src.is_file():
            shutil.copy2(src, stage_root / rel)
    quickstart = root / "docs" / "QUICKSTART.txt"
    if quickstart.is_file():
        shutil.copy2(quickstart, stage_root / "使用必看.txt")

    (stage_root / "config").mkdir(parents=True, exist_ok=True)
    shutil.copytree(root / "data", stage_root / "data", dirs_exist_ok=True)
    shutil.copytree(root / "assets" / "locales", stage_root / "locales", dirs_exist_ok=True)
    shutil.copytree(root / "assets" / "tasks", stage_root / "tasks", dirs_exist_ok=True)

    def _ignore_res(cur: str, names: list[str]) -> set[str]:
        if not include_ocr_onnx and Path(cur).as_posix().endswith("model/ocr"):
            return {n for n in names if n.endswith(".onnx")}
        return set()

    shutil.copytree(
        root / "assets" / "resource",
        stage_root / "resource",
        ignore=_ignore_res,
        dirs_exist_ok=True,
    )
    if (root / "assets" / "resource_adb").is_dir():
        shutil.copytree(root / "assets" / "resource_adb", stage_root / "resource_adb", dirs_exist_ok=True)


def _write_build_metadata(
    stage_root: Path, target: TargetSpec, version: str, channel: str, mode: str
) -> None:
    cst = timezone(timedelta(hours=8))
    info = {
        "name": "MaaSilverPalace",
        "version": version,
        "channel": channel,
        "bundle_mode": mode,
        "platform": target.platform_id,
        "runtime": "go-purego-cgo0",
        "mxu_tag": MXU_TAG,
        "maafw_tag": MAAFW_TAG,
        "built_at": datetime.now(UTC).astimezone(cst).isoformat(timespec="seconds"),
    }
    (stage_root / "BUILD_INFO.json").write_text(
        json.dumps(info, indent=2, ensure_ascii=False) + "\n", encoding="utf-8"
    )


def _write_bootstrap_manifest(stage_root: Path, full_archive: Path, version: str) -> None:
    full_name = full_archive.name
    upstream = f"https://github.com/ArsvineZhu/MaaSilverPalace/releases/download/{version}/{full_name}"
    manifest = {
        "version": version,
        "name": full_name,
        "sha256": _sha256_file(full_archive),
        "urls": _mirror_urls(upstream),
    }
    setup_dir = stage_root / "setup"
    setup_dir.mkdir(parents=True, exist_ok=True)
    (setup_dir / "bootstrap_manifest.json").write_text(
        json.dumps(manifest, indent=2, ensure_ascii=False) + "\n", encoding="utf-8"
    )


def install_mxu(
    archive_path: Path,
    stage_root: Path,
    target: TargetSpec,
    root: Path,
    cache_dir: Path,
    *,
    no_mirror: bool = False,
) -> Path:
    """将固定版本 MXU 的平台入口安装为项目主程序。"""
    entry = {"windows": "mxu.exe", "linux": "mxu", "darwin": "mxu.app/Contents/MacOS/mxu"}[target.goos]
    destination = stage_root / f"MaaSilverPalace{target.exe_ext}"
    stage_root.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="maasp-mxu-") as tmp:
        extracted = Path(tmp)
        _extract_archive_filtered(archive_path, extracted, exclude_names=frozenset({"LICENSE", "README.md"}))
        source = extracted / entry
        if not source.is_file():
            raise RuntimeError(f"MXU archive missing expected entry: {entry}")
        if target.goos == "windows":
            if os.name != "nt":
                raise RuntimeError("Windows MXU icon editing requires a Windows build host")
            tool_name = "rcedit-x64.exe"
            tool_url = f"https://github.com/electron/rcedit/releases/download/{RCEDIT_TAG}/{tool_name}"
            urls = [tool_url] if no_mirror else _mirror_urls(tool_url)
            tool = _download_first(urls, cache_dir / f"rcedit-{RCEDIT_TAG}" / tool_name)
            subprocess.run(
                [str(tool), str(source), "--set-icon", str(root / "assets/branding/logo.ico")], check=True
            )
        shutil.copy2(source, destination)
        if target.goos != "windows":
            destination.chmod(0o755)
    return destination


def _compile_setup(root: Path, target: TargetSpec, version: str, stage_root: Path) -> None:
    env = {**_toolchain_env(root), "GOOS": target.goos, "GOARCH": target.goarch, "CGO_ENABLED": "0"}
    go_bin = shutil.which("go", path=env.get("PATH")) or "go"
    subprocess.run(
        [
            go_bin,
            "build",
            "-trimpath",
            f"-ldflags=-s -w -X github.com/ArsvineZhu/MaaSilverPalace/internal/contract.Build={version}",
            "-o",
            str(stage_root / "MaaSilverPalace-Setup.exe"),
            "./cmd/setup",
        ],
        cwd=root,
        env=env,
        check=True,
    )


def _populate_full_runtime(root: Path, stage_root: Path, target: TargetSpec, cache_dir: Path) -> None:
    mxu_upstream = f"https://github.com/MaaXYZ/MXU/releases/download/{MXU_TAG}/{target.mxu_asset}"
    mxu_zip = _download_first(_mirror_urls(mxu_upstream), cache_dir / target.mxu_asset)
    install_mxu(mxu_zip, stage_root, target, root, cache_dir)

    local_maafw = root.parent / ".toolchains" / f"maafw-{target.platform_id}"
    if local_maafw.is_dir():
        shutil.copytree(local_maafw, stage_root / "maafw", dirs_exist_ok=True)
    else:
        maa_upstream = (
            f"https://github.com/MaaXYZ/MaaFramework/releases/download/{MAAFW_TAG}/{target.maafw_asset}"
        )
        maa_zip = _download_first(_mirror_urls(maa_upstream), cache_dir / target.maafw_asset)
        _extract_zip_filtered(maa_zip, stage_root / "maafw", strip_prefix="bin/")

    ocr_dir = stage_root / "resource" / "base" / "model" / "ocr"
    ocr_dir.mkdir(parents=True, exist_ok=True)
    for model_file in ("det.onnx", "rec.onnx"):
        target_model = ocr_dir / model_file
        if not target_model.is_file() or target_model.stat().st_size < 512 * 1024:
            cached = _download_first(_ocr_urls(model_file), cache_dir / model_file)
            shutil.copy2(cached, target_model)


def _zip_directory(src_dir: Path, archive_path: Path, *, unix_exec: bool = False) -> None:
    archive_path.parent.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(archive_path, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=6) as zf:
        for file_path in sorted(src_dir.rglob("*")):
            if not file_path.is_file():
                continue
            # MXU overlays extraction-root entries onto the existing installation.
            arcname = file_path.relative_to(src_dir).as_posix()
            if not unix_exec:
                zf.write(file_path, arcname)
                continue
            info = zipfile.ZipInfo.from_file(file_path, arcname)
            info.create_system = 3
            info.compress_type = zipfile.ZIP_DEFLATED
            is_exec = file_path.suffix in ("", ".so", ".dylib")
            info.external_attr = (0o100755 if is_exec else 0o100644) << 16
            with file_path.open("rb") as src, zf.open(info, "w") as dst:
                shutil.copyfileobj(src, dst)


def build_bundles(
    *,
    root: Path,
    platform_id: PlatformID,
    mode: BundleMode,
    version: str,
    channel: str,
    out_dir: Path,
    cache_dir: Path,
    prebuilt_native_dir: Path | None = None,
) -> list[Path]:
    target = TARGETS[platform_id]
    if mode != "full" and target.goos != "windows":
        raise ValueError("Online setup is available only for Windows")
    modes: tuple[Literal["full", "online"], ...] = ("full", "online") if mode == "both" else (mode,)
    work_dir = out_dir / "_staging"
    created: list[Path] = []

    for cur_mode in modes:
        prefix = "MaaSilverPalace-Setup" if cur_mode == "online" else "MaaSilverPalace"
        pkg_name = f"{prefix}-{target.platform_id}-{version}"
        stage_root = work_dir / pkg_name
        if stage_root.exists():
            shutil.rmtree(stage_root)
        stage_root.mkdir(parents=True, exist_ok=True)

        if cur_mode == "full":
            _copy_project_payload(root, stage_root, include_ocr_onnx=True)
            _populate_full_runtime(root, stage_root, target, cache_dir)
            _compile_go_binaries(root, target, version, stage_root, prebuilt_native_dir=prebuilt_native_dir)
        else:
            full_archive = out_dir / f"MaaSilverPalace-{target.platform_id}-{version}.zip"
            if not full_archive.is_file():
                raise FileNotFoundError(f"Build the matching full archive first: {full_archive}")
            _write_bootstrap_manifest(stage_root, full_archive, version)
            _compile_setup(root, target, version, stage_root)
            for src, dest in ((root / "LICENSE", "LICENSE"), (root / "docs/QUICKSTART.txt", "使用必看.txt")):
                shutil.copy2(src, stage_root / dest)
        if cur_mode == "full":
            _write_build_metadata(stage_root, target, version, channel, cur_mode)

        archive = out_dir / f"{pkg_name}.zip"
        _zip_directory(stage_root, archive, unix_exec=(target.goos != "windows"))
        shutil.rmtree(stage_root)
        created.append(archive)

    if work_dir.exists() and not any(work_dir.iterdir()):
        work_dir.rmdir()

    sums_path = out_dir / "SHA256SUMS.txt"
    existing: dict[str, str] = {}
    if sums_path.is_file():
        for line in sums_path.read_text(encoding="utf-8").splitlines():
            parts = line.strip().split()
            if len(parts) == 2:
                existing[parts[1]] = parts[0]
    for arc in created:
        existing[arc.name] = _sha256_file(arc)
    sums_text = "".join(f"{existing[k]}  {k}\n" for k in sorted(existing))
    sums_path.write_text(sums_text, encoding="utf-8", newline="\n")
    return created


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Package pure-Go MaaSilverPalace release bundles.")
    parser.add_argument("--root", type=Path, default=ROOT)
    parser.add_argument(
        "--platform",
        default="win-x86_64",
        choices=tuple(TARGETS.keys()),
        help="Target OS/arch bundle identifier.",
    )
    parser.add_argument("--bundle", default="both", choices=("full", "online", "both"))
    parser.add_argument("--version", required=True)
    parser.add_argument("--channel", default="dev")
    parser.add_argument("--out-dir", type=Path, default=DEFAULT_RELEASE_DIR)
    parser.add_argument("--cache-dir", type=Path, default=DEFAULT_CACHE_DIR)
    parser.add_argument(
        "--prebuilt-native-dir",
        type=Path,
        default=None,
        help="Optional directory containing prebuilt <platform_id>/<libsp_native.*> binaries.",
    )
    args = parser.parse_args(argv)

    prebuilt_dir = cast("Path | None", args.prebuilt_native_dir)
    archives = build_bundles(
        root=args.root.resolve(),
        platform_id=cast("PlatformID", args.platform),
        mode=cast("BundleMode", args.bundle),
        version=str(args.version),
        channel=str(args.channel),
        out_dir=args.out_dir.resolve(),
        cache_dir=args.cache_dir.resolve(),
        prebuilt_native_dir=prebuilt_dir.resolve() if prebuilt_dir is not None else None,
    )
    for arc in archives:
        print(f"Built {arc} ({arc.stat().st_size:,} bytes)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
