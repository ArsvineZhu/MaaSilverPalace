"""Stage, launch, and bundle MaaSilverPalace with the official MXU (PI v2) desktop GUI."""

from __future__ import annotations

import argparse
import ctypes
import hashlib
import json
import os
import shutil
import struct
import subprocess
import sys
import zipfile
from ctypes import wintypes
from datetime import UTC, datetime, timedelta, timezone
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[1]
DEFAULT_GUI_DIR = ROOT / "dist" / "gui"
DEFAULT_RELEASE_DIR = ROOT / "dist" / "release"
APP_ICON_PATH = ROOT / "assets" / "branding" / "logo.ico"
MXU_REPO = "MaaXYZ/MXU"
MXU_TAG = "v2.13.1"
MXU_ASSET = f"MXU-win-x86_64-{MXU_TAG}.zip"
EXE_NAME = "MaaSilverPalace.exe"
_PROJECT_DIR_PREFIX = "{PROJECT_DIR}/"
_STDLIB_EXCLUDE = frozenset(
    {"Doc", "include", "libs", "test", "idlelib", "tkinter", "ensurepip", "turtledemo", "pydoc_data"}
)
_SITE_PACKAGES = (
    "maa",
    "cv2",
    "numpy",
    "numpy.libs",
    "jsonschema",
    "jsonschema_specifications",
    "referencing",
    "rpds",
    "attr",
    "attrs",
    "strenum",
)
_DLL_EXCLUDE_PREFIXES = ("tcl", "tk", "_tkinter", "sqlite3", "_sqlite3")
_LIB_EXCLUDE_SUFFIXES = (".pyi", ".lib", ".h")
_OCR_ASSETS_COMMIT = "dabcd4681ac990dc4361de26416d986abd80e4aa"
_OCR_MIRRORS: dict[str, tuple[str, ...]] = {
    "det.onnx": (
        f"https://cdn.jsdelivr.net/gh/MaaXYZ/MaaCommonAssets@{_OCR_ASSETS_COMMIT}/OCR/ppocr_v6/small/det.onnx",
        f"https://fastly.jsdelivr.net/gh/MaaXYZ/MaaCommonAssets@{_OCR_ASSETS_COMMIT}/OCR/ppocr_v6/small/det.onnx",
        f"https://gh-proxy.org/https://raw.githubusercontent.com/MaaXYZ/MaaCommonAssets/{_OCR_ASSETS_COMMIT}/OCR/ppocr_v6/small/det.onnx",
        f"https://ghfast.top/https://raw.githubusercontent.com/MaaXYZ/MaaCommonAssets/{_OCR_ASSETS_COMMIT}/OCR/ppocr_v6/small/det.onnx",
        f"https://gh-proxy.com/https://raw.githubusercontent.com/MaaXYZ/MaaCommonAssets/{_OCR_ASSETS_COMMIT}/OCR/ppocr_v6/small/det.onnx",
        f"https://raw.githubusercontent.com/MaaXYZ/MaaCommonAssets/{_OCR_ASSETS_COMMIT}/OCR/ppocr_v6/small/det.onnx",
    ),
    "rec.onnx": (
        f"https://gh-proxy.org/https://raw.githubusercontent.com/MaaXYZ/MaaCommonAssets/{_OCR_ASSETS_COMMIT}/OCR/ppocr_v6/small/rec.onnx",
        f"https://ghfast.top/https://raw.githubusercontent.com/MaaXYZ/MaaCommonAssets/{_OCR_ASSETS_COMMIT}/OCR/ppocr_v6/small/rec.onnx",
        f"https://hk.gh-proxy.org/https://raw.githubusercontent.com/MaaXYZ/MaaCommonAssets/{_OCR_ASSETS_COMMIT}/OCR/ppocr_v6/small/rec.onnx",
        f"https://gh-proxy.com/https://raw.githubusercontent.com/MaaXYZ/MaaCommonAssets/{_OCR_ASSETS_COMMIT}/OCR/ppocr_v6/small/rec.onnx",
        f"https://raw.githubusercontent.com/MaaXYZ/MaaCommonAssets/{_OCR_ASSETS_COMMIT}/OCR/ppocr_v6/small/rec.onnx",
    ),
}
_README_TXT = (
    "MaaSilverPalace (Windows Portable GUI)\n"
    "=====================================\n\n"
    "1. Unzip this folder to a short path (for example D:\\MaaSilverPalace).\n"
    "2. Launch Silver Palace in 16:9 windowed mode (1280x720 or 1920x1080).\n"
    "3. Run MaaSilverPalace.exe as Administrator (required for Win32 background input).\n"
    "4. Select Win32 Background, choose the SilverPalace window, select CN or Global-EN, and click Start.\n\n"
    "Website: https://maasp.arsvine.com\n"
    "Docs & Issues: https://github.com/ArsvineZhu/MaaSilverPalace\n"
)
_ONLINE_README_TXT = (
    "MaaSilverPalace (Windows Online Bootstrapper)\n"
    "=============================================\n\n"
    "1. Unzip this folder to a short ASCII path (for example D:\\MaaSilverPalace).\n"
    "2. Launch Silver Palace in 16:9 windowed mode (1280x720 or 1920x1080).\n"
    "3. Double-click MaaSilverPalace.exe (run as Administrator for Win32 background input).\n"
    "   On first launch it automatically downloads the isolated Python 3.14 runtime,\n"
    "   locked dependencies, MaaFramework binaries, and PaddleOCR models (CN mirrors first).\n"
    "   Subsequent launches open the GUI directly.\n\n"
    "To repair the environment: MaaSilverPalace.exe --repair (or Setup-And-Launch.cmd -Repair)\n"
    "Website: https://maasp.arsvine.com\n"
    "Docs & Issues: https://github.com/ArsvineZhu/MaaSilverPalace\n"
)


def _embed_exe_icon(exe_path: Path, ico_path: Path) -> None:
    """Replace the PE RT_GROUP_ICON / RT_ICON resources of ``exe_path`` with ``ico_path``."""
    if sys.platform != "win32" or not ico_path.is_file():
        return
    data = ico_path.read_bytes()
    if len(data) < 6:
        raise ValueError(f"Invalid .ico file (too small): {ico_path}")
    reserved, ico_type, count = struct.unpack_from("<HHH", data, 0)
    if reserved != 0 or ico_type != 1 or count <= 0:
        raise ValueError(f"Invalid .ico header in {ico_path}: {(reserved, ico_type, count)}")

    entries: list[tuple[int, int, int, int, int, int, bytes]] = []
    for idx in range(count):
        w, h, cols, res, planes, bpp, size, off = struct.unpack_from("<BBBBHHII", data, 6 + idx * 16)
        img = data[off : off + size]
        if len(img) != size:
            raise ValueError(f"Truncated icon entry {idx} in {ico_path}")
        entries.append((w, h, cols, res, planes or 1, bpp or 32, img))

    kernel32 = ctypes.WinDLL("kernel32", use_last_error=True)
    kernel32.LoadLibraryExW.argtypes = [wintypes.LPCWSTR, wintypes.HANDLE, wintypes.DWORD]
    kernel32.LoadLibraryExW.restype = wintypes.HMODULE
    kernel32.FreeLibrary.argtypes = [wintypes.HMODULE]
    kernel32.EnumResourceNamesW.argtypes = [
        wintypes.HMODULE,
        ctypes.c_void_p,
        ctypes.c_void_p,
        wintypes.LPARAM,
    ]
    kernel32.EnumResourceLanguagesW.argtypes = [
        wintypes.HMODULE,
        ctypes.c_void_p,
        ctypes.c_void_p,
        ctypes.c_void_p,
        wintypes.LPARAM,
    ]
    kernel32.BeginUpdateResourceW.argtypes = [wintypes.LPCWSTR, wintypes.BOOL]
    kernel32.BeginUpdateResourceW.restype = wintypes.HANDLE
    kernel32.UpdateResourceW.argtypes = [
        wintypes.HANDLE,
        ctypes.c_void_p,
        ctypes.c_void_p,
        wintypes.WORD,
        ctypes.c_void_p,
        wintypes.DWORD,
    ]
    kernel32.UpdateResourceW.restype = wintypes.BOOL
    kernel32.EndUpdateResourceW.argtypes = [wintypes.HANDLE, wintypes.BOOL]
    kernel32.EndUpdateResourceW.restype = wintypes.BOOL

    rt_icon, rt_group_icon = 3, 14
    enum_names_t = ctypes.WINFUNCTYPE(
        wintypes.BOOL, wintypes.HMODULE, ctypes.c_void_p, ctypes.c_void_p, wintypes.LPARAM
    )
    enum_langs_t = ctypes.WINFUNCTYPE(
        wintypes.BOOL, wintypes.HMODULE, ctypes.c_void_p, ctypes.c_void_p, wintypes.WORD, wintypes.LPARAM
    )

    existing: dict[int, list[tuple[int | str, int]]] = {rt_group_icon: [], rt_icon: []}
    hmod = kernel32.LoadLibraryExW(str(exe_path), None, 0x0002)
    if hmod:
        try:
            for rtype in (rt_group_icon, rt_icon):

                def _on_name(
                    h: Any, t: Any, name: Any, _lp: Any, target: list[tuple[int | str, int]] = existing[rtype]
                ) -> bool:
                    rid: int | str = int(name) if int(name) < 0x10000 else ctypes.wstring_at(name)

                    def _on_lang(_h2: Any, _t2: Any, _n2: Any, lang: int, _lp2: Any) -> bool:
                        target.append((rid, int(lang)))
                        return True

                    kernel32.EnumResourceLanguagesW(
                        h, ctypes.c_void_p(t), ctypes.c_void_p(name), enum_langs_t(_on_lang), 0
                    )
                    return True

                kernel32.EnumResourceNamesW(hmod, ctypes.c_void_p(rtype), enum_names_t(_on_name), 0)
        finally:
            kernel32.FreeLibrary(hmod)

    group_id: int | str = existing[rt_group_icon][0][0] if existing[rt_group_icon] else 32512
    lang_id = existing[rt_group_icon][0][1] if existing[rt_group_icon] else 1033

    def _name_arg(rid: int | str) -> Any:
        return ctypes.c_void_p(rid) if isinstance(rid, int) else ctypes.c_wchar_p(rid)

    hupd = kernel32.BeginUpdateResourceW(str(exe_path), False)
    if not hupd:
        raise OSError(f"BeginUpdateResourceW failed for {exe_path} (err={ctypes.get_last_error()})")
    committed = False
    try:
        for rtype in (rt_group_icon, rt_icon):
            for old_id, old_lang in existing[rtype]:
                kernel32.UpdateResourceW(hupd, ctypes.c_void_p(rtype), _name_arg(old_id), old_lang, None, 0)

        grp = bytearray(struct.pack("<HHH", 0, 1, len(entries)))
        for idx, (w, h, cols, res, planes, bpp, img) in enumerate(entries, start=1):
            if not kernel32.UpdateResourceW(
                hupd, ctypes.c_void_p(rt_icon), ctypes.c_void_p(idx), lang_id, img, len(img)
            ):
                raise OSError(f"UpdateResourceW(RT_ICON, {idx}) failed (err={ctypes.get_last_error()})")
            grp.extend(struct.pack("<BBBBHHIH", w, h, cols, res, planes, bpp, len(img), idx))

        grp_bytes = bytes(grp)
        if not kernel32.UpdateResourceW(
            hupd, ctypes.c_void_p(rt_group_icon), _name_arg(group_id), lang_id, grp_bytes, len(grp_bytes)
        ):
            raise OSError(f"UpdateResourceW(RT_GROUP_ICON) failed (err={ctypes.get_last_error()})")
        if not kernel32.EndUpdateResourceW(hupd, False):
            raise OSError(f"EndUpdateResourceW failed (err={ctypes.get_last_error()})")
        committed = True
    finally:
        if not committed:
            kernel32.EndUpdateResourceW(hupd, True)


def _download_mxu(cache_root: Path, exe_path: Path, *, force: bool) -> Path:
    if exe_path.is_file() and not force:
        return exe_path
    exe_path.parent.mkdir(parents=True, exist_ok=True)
    cache_dir = cache_root / ".cache"
    cache_dir.mkdir(parents=True, exist_ok=True)
    archive = cache_dir / MXU_ASSET
    if force or not archive.is_file():
        cmd = [
            "gh",
            "release",
            "download",
            MXU_TAG,
            "-R",
            MXU_REPO,
            "-p",
            MXU_ASSET,
            "-D",
            str(cache_dir),
            "--clobber",
        ]
        subprocess.run(cmd, check=True)
    with zipfile.ZipFile(archive) as zf:
        exe_members = [m for m in zf.namelist() if m.lower().endswith(".exe")]
        if not exe_members:
            raise FileNotFoundError(f"No .exe found inside {archive}")
        member = next((m for m in exe_members if Path(m).name.lower() == "mxu.exe"), exe_members[0])
        with zf.open(member) as src, exe_path.open("wb") as dst:
            shutil.copyfileobj(src, dst)
    _embed_exe_icon(exe_path, APP_ICON_PATH)
    return exe_path


def _sync_maafw(target_dir: Path) -> Path:
    src_bin = ROOT / ".venv" / "Lib" / "site-packages" / "maa" / "bin"
    if not src_bin.is_dir():
        raise FileNotFoundError(f"MaaFramework bin directory not found: {src_bin}")
    dst_bin = target_dir / "maafw"
    shutil.copytree(src_bin, dst_bin, dirs_exist_ok=True)
    return dst_bin


def _ignore_pycache(_dir: str, names: list[str]) -> set[str]:
    return {n for n in names if n == "__pycache__" or n.endswith(".pyc")}


def _link_dir(src_dir: Path, dst_dir: Path) -> Path:
    if dst_dir.exists() or dst_dir.is_symlink():
        if dst_dir.resolve() == src_dir.resolve():
            return dst_dir
        if dst_dir.is_dir() and not dst_dir.is_symlink():
            subprocess.run(["cmd", "/c", "rmdir", str(dst_dir)], check=True)
        else:
            dst_dir.unlink()
    subprocess.run(["cmd", "/c", "mklink", "/J", str(dst_dir), str(src_dir)], check=True)
    return dst_dir


def _rewrite_resource_paths(doc: dict[str, Any]) -> None:
    for res in doc.get("resource", []):
        if isinstance(res, dict) and isinstance(res.get("path"), list):
            res["path"] = [
                f"./{p[len(_PROJECT_DIR_PREFIX) :]}"
                if isinstance(p, str) and p.startswith(_PROJECT_DIR_PREFIX)
                else p
                for p in res["path"]
            ]


def _write_runtime_interface(
    out_dir: Path,
    *,
    python_exec: str,
    agent_main: str,
    pretask_main: str,
    version: str | None = None,
    mirrorchyan_rid: str = "",
) -> Path:
    doc: dict[str, Any] = json.loads((ROOT / "assets" / "interface.json").read_text(encoding="utf-8"))
    if version:
        doc["version"] = version
    if mirrorchyan_rid:
        doc["mirrorchyan_rid"] = mirrorchyan_rid
        doc["mirrorchyan_multiplatform"] = False
    _rewrite_resource_paths(doc)
    doc["agent"] = {"child_exec": python_exec, "child_args": [agent_main]}
    if isinstance(doc.get("pretask"), list):
        for pt in doc["pretask"]:
            if isinstance(pt, dict):
                pt.pop("child_exec", None)
                pt.pop("child_args", None)
                pt["exec"] = python_exec
                pt["args"] = [pretask_main]
    out_path = out_dir / "interface.json"
    out_path.write_text(json.dumps(doc, indent=2, ensure_ascii=False) + "\n", encoding="utf-8", newline="\n")
    return out_path


def _default_build_stamp() -> str:
    stamp = datetime.now(timezone(timedelta(hours=8))).strftime("%Y%m%d.%H%M")
    sha = _resolve_git_commit()[:7]
    return f"{stamp}-{sha}" if sha else stamp


def _resolve_git_commit() -> str:
    env_sha = os.environ.get("GITHUB_SHA", "").strip()
    if env_sha:
        return env_sha
    proc = subprocess.run(["git", "rev-parse", "HEAD"], cwd=ROOT, capture_output=True, text=True, check=False)
    return proc.stdout.strip() if proc.returncode == 0 else ""


def _copy_embedded_python(bundle_dir: Path) -> Path:
    base = Path(sys.base_prefix)
    py_dir = bundle_dir / "python"
    py_dir.mkdir(parents=True, exist_ok=True)
    for src in sorted(base.iterdir()):
        if src.is_file() and (src.name in {"python.exe", "pythonw.exe"} or src.suffix.lower() == ".dll"):
            shutil.copy2(src, py_dir / src.name)
    if (base / "DLLs").is_dir():

        def _ignore_dlls(_dir: str, names: list[str]) -> set[str]:
            return {
                n
                for n in names
                if n == "__pycache__"
                or n.endswith(".pyc")
                or (n.lower().startswith(_DLL_EXCLUDE_PREFIXES) and n.lower().endswith((".dll", ".pyd")))
            }

        shutil.copytree(base / "DLLs", py_dir / "DLLs", ignore=_ignore_dlls, dirs_exist_ok=True)

    def _ignore_lib(directory: str, names: list[str]) -> set[str]:
        skip = {
            n
            for n in names
            if n == "__pycache__" or n.endswith(".pyc") or n.lower().endswith(_LIB_EXCLUDE_SUFFIXES)
        }
        if Path(directory).resolve() == (base / "Lib").resolve():
            skip.update(_STDLIB_EXCLUDE | {"site-packages"})
        return skip

    shutil.copytree(base / "Lib", py_dir / "Lib", ignore=_ignore_lib, dirs_exist_ok=True)
    dst_sp = py_dir / "Lib" / "site-packages"
    dst_sp.mkdir(parents=True, exist_ok=True)
    src_sp = Path(sys.prefix) / "Lib" / "site-packages"
    for pkg in _SITE_PACKAGES:
        sp_item = src_sp / pkg
        if not sp_item.exists():
            continue
        if sp_item.is_dir():

            def _ignore_pkg(d: str, names: list[str], target_pkg: str = pkg) -> set[str]:
                drop = {
                    n
                    for n in names
                    if n == "__pycache__" or n.endswith(".pyc") or n.lower().endswith(_LIB_EXCLUDE_SUFFIXES)
                }
                if target_pkg == "maa" and Path(d).resolve() == (src_sp / "maa").resolve():
                    drop.add("bin")
                if target_pkg == "cv2":
                    drop.update(
                        n
                        for n in names
                        if n.lower().startswith("opencv_videoio_ffmpeg") and n.lower().endswith(".dll")
                    )
                return drop

            shutil.copytree(sp_item, dst_sp / pkg, ignore=_ignore_pkg, dirs_exist_ok=True)
        else:
            shutil.copy2(sp_item, dst_sp / pkg)
    return py_dir


def _sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def _copy_common_payload(bundle_dir: Path, *, exclude_ocr_models: bool) -> None:
    def _ignore_res(d: str, names: list[str]) -> set[str]:
        skip = _ignore_pycache(d, names)
        if (
            exclude_ocr_models
            and Path(d).resolve() == (ROOT / "assets" / "resource" / "base" / "model" / "ocr").resolve()
        ):
            skip.update(_OCR_MIRRORS.keys())
        return skip

    shutil.copytree(ROOT / "assets" / "resource", bundle_dir / "resource", ignore=_ignore_res)
    shutil.copytree(ROOT / "assets" / "locales", bundle_dir / "locales", ignore=_ignore_pycache)
    (bundle_dir / "agent").mkdir(parents=True, exist_ok=True)
    for fn in ("main.py", "pretask_launch.py"):
        shutil.copy2(ROOT / "agent" / fn, bundle_dir / "agent" / fn)
    shutil.copytree(ROOT / "src" / "maasp", bundle_dir / "src" / "maasp", ignore=_ignore_pycache)
    shutil.copytree(ROOT / "data", bundle_dir / "data", ignore=_ignore_pycache)
    shutil.copytree(ROOT / "schemas", bundle_dir / "schemas", ignore=_ignore_pycache)
    (bundle_dir / "config").mkdir(parents=True, exist_ok=True)
    shutil.copy2(ROOT / "config" / "registry.toml", bundle_dir / "config" / "registry.toml")
    for doc_name in ("LICENSE", "THIRD_PARTY_NOTICES.md"):
        src_doc = ROOT / doc_name
        if src_doc.is_file():
            shutil.copy2(src_doc, bundle_dir / doc_name)


def _write_ocr_manifest(bundle_dir: Path) -> Path:
    ocr_dir = ROOT / "assets" / "resource" / "base" / "model" / "ocr"
    files: list[dict[str, Any]] = []
    for name, urls in _OCR_MIRRORS.items():
        model_path = ocr_dir / name
        if not model_path.is_file():
            raise FileNotFoundError(f"OCR model not found for manifest generation: {model_path}")
        files.append(
            {
                "name": name,
                "sizeBytes": model_path.stat().st_size,
                "sha256": _sha256_file(model_path),
                "urls": list(urls),
            }
        )
    out = bundle_dir / "setup" / "ocr_manifest.json"
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(json.dumps({"files": files}, indent=2) + "\n", encoding="utf-8", newline="\n")
    return out


def _archive_bundle(release_dir: Path, bundle_dir: Path, stem: str) -> tuple[Path, str]:
    zip_path = release_dir / f"{stem}.zip"
    if zip_path.exists():
        zip_path.unlink()
    with zipfile.ZipFile(zip_path, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=9) as zf:
        for file_path in sorted(bundle_dir.rglob("*")):
            if file_path.is_file():
                zf.write(file_path, arcname=file_path.relative_to(release_dir).as_posix())
    return zip_path, _sha256_file(zip_path)


def _write_build_info(bundle_dir: Path, version: str, channel: str, bundle_kind: str) -> None:
    commit = _resolve_git_commit()
    build_info = {
        "version": version,
        "commit": commit,
        "short_sha": commit[:7],
        "built_at": datetime.now(UTC).isoformat(),
        "channel": channel,
        "bundle": bundle_kind,
    }
    (bundle_dir / "BUILD_INFO.json").write_text(
        json.dumps(build_info, indent=2, ensure_ascii=False) + "\n", encoding="utf-8", newline="\n"
    )


def _find_csc() -> Path:
    sys_root = Path(os.environ.get("SYSTEMROOT", r"C:\Windows"))
    for fw in ("Framework64", "Framework"):
        candidates = sorted((sys_root / "Microsoft.NET" / fw).glob("v4.*/csc.exe"))
        if candidates:
            return candidates[-1]
    hit = shutil.which("csc.exe") or shutil.which("csc")
    if hit:
        return Path(hit)
    raise FileNotFoundError(".NET Framework 4 csc.exe not found; required for online launcher.")


def _compile_online_launcher(out_exe: Path) -> Path:
    src_cs = ROOT / "assets" / "setup" / "OnlineLauncher.cs"
    cmd = [
        str(_find_csc()),
        "/nologo",
        "/target:winexe",
        "/platform:x64",
        "/optimize+",
        "/utf8output",
        f"/win32icon:{APP_ICON_PATH}",
        "/r:System.dll",
        "/r:System.Core.dll",
        "/r:System.Drawing.dll",
        "/r:System.Windows.Forms.dll",
        f"/out:{out_exe}",
        str(src_cs),
    ]
    subprocess.run(cmd, check=True)
    return out_exe


def _build_release_bundle(
    release_dir: Path,
    version: str,
    *,
    force_download: bool,
    channel: str = "release",
    bundle_kind: str = "full",
    mirrorchyan_rid: str = "",
) -> tuple[Path, str]:
    is_online = bundle_kind == "online"
    stem = (
        f"MaaSilverPalace-win-x86_64-{version}-online"
        if is_online
        else f"MaaSilverPalace-win-x86_64-{version}"
    )
    bundle_dir = release_dir / stem
    if bundle_dir.exists():
        shutil.rmtree(bundle_dir)
    app_dir = (bundle_dir / "app") if is_online else bundle_dir
    app_dir.mkdir(parents=True, exist_ok=True)

    _download_mxu(DEFAULT_GUI_DIR, app_dir / EXE_NAME, force=force_download)
    _copy_common_payload(app_dir, exclude_ocr_models=is_online)

    if is_online:
        uv_bin = shutil.which("uv")
        if not uv_bin:
            raise FileNotFoundError("uv executable not found in PATH; required for online bootstrapper.")
        (app_dir / "bin").mkdir(parents=True, exist_ok=True)
        shutil.copy2(uv_bin, app_dir / "bin" / "uv.exe")
        shutil.copy2(ROOT / "pyproject.toml", app_dir / "pyproject.toml")
        shutil.copy2(ROOT / "uv.lock", app_dir / "uv.lock")
        setup_dir = app_dir / "setup"
        setup_dir.mkdir(parents=True, exist_ok=True)
        subprocess.run(
            [
                uv_bin,
                "export",
                "--frozen",
                "--no-dev",
                "--no-emit-project",
                "--no-annotate",
                "--format",
                "requirements-txt",
                "-o",
                str(setup_dir / "requirements.lock.txt"),
            ],
            cwd=ROOT,
            check=True,
        )
        shutil.copy2(ROOT / "assets" / "setup" / "install_runtime.ps1", setup_dir / "install_runtime.ps1")
        _write_ocr_manifest(app_dir)
        shutil.copy2(ROOT / "assets" / "setup" / "Setup-And-Launch.cmd", bundle_dir / "Setup-And-Launch.cmd")
        for doc_name in ("LICENSE", "THIRD_PARTY_NOTICES.md"):
            if (ROOT / doc_name).is_file():
                shutil.copy2(ROOT / doc_name, bundle_dir / doc_name)
        _write_build_info(bundle_dir, version, channel, bundle_kind)
        _compile_online_launcher(bundle_dir / EXE_NAME)
        (bundle_dir / "README.txt").write_text(_ONLINE_README_TXT, encoding="utf-8", newline="\n")
        python_exec = ".venv/Scripts/python.exe"
    else:
        _sync_maafw(app_dir)
        _copy_embedded_python(app_dir)
        (bundle_dir / "README.txt").write_text(_README_TXT, encoding="utf-8", newline="\n")
        python_exec = "python/python.exe"

    _write_build_info(app_dir, version, channel, bundle_kind)
    _write_runtime_interface(
        app_dir,
        python_exec=python_exec,
        agent_main="agent/main.py",
        pretask_main="agent/pretask_launch.py",
        version=version,
        mirrorchyan_rid=mirrorchyan_rid,
    )
    return _archive_bundle(release_dir, bundle_dir, stem)


def _write_sha256_sums(release_dir: Path, entries: list[tuple[Path, str]]) -> Path:
    sums_path = release_dir / "SHA256SUMS.txt"
    lines = [f"{sha}  {zip_path.name}" for zip_path, sha in sorted(entries, key=lambda item: item[0].name)]
    sums_path.write_text("\n".join(lines) + "\n", encoding="utf-8", newline="\n")
    return sums_path


def _launch_exe(exe_path: Path, gui_dir: Path) -> int:
    flags = (
        subprocess.DETACHED_PROCESS | subprocess.CREATE_NEW_PROCESS_GROUP if sys.platform == "win32" else 0
    )
    proc = subprocess.Popen(
        [str(exe_path)],
        cwd=str(gui_dir),
        env=os.environ.copy(),
        stdin=subprocess.DEVNULL,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
        creationflags=flags,
        close_fds=True,
    )
    return int(proc.pid)


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Stage, launch, or package MaaSilverPalace MXU GUI.")
    parser.add_argument("--gui-dir", type=Path, default=DEFAULT_GUI_DIR)
    parser.add_argument("--release-dir", type=Path, default=DEFAULT_RELEASE_DIR)
    parser.add_argument("--release", action="store_true")
    parser.add_argument("--bundle", choices=("full", "online", "both"), default="full")
    parser.add_argument("--version", default=None)
    parser.add_argument("--channel", default="release")
    parser.add_argument("--mirrorchyan-rid", default=os.environ.get("MIRRORCHYAN_RID", "").strip())
    parser.add_argument("--stage-only", action="store_true")
    parser.add_argument("--no-launch", action="store_true")
    parser.add_argument("--force-download", action="store_true")
    args = parser.parse_args(argv)

    if args.release:
        release_dir = args.release_dir.resolve()
        version = str(args.version).strip() if args.version else _default_build_stamp()
        kinds = ("full", "online") if args.bundle == "both" else (args.bundle,)
        built: list[tuple[Path, str]] = []
        for kind in kinds:
            zip_path, sha = _build_release_bundle(
                release_dir,
                version,
                force_download=bool(args.force_download),
                channel=str(args.channel),
                bundle_kind=kind,
                mirrorchyan_rid=str(args.mirrorchyan_rid).strip(),
            )
            built.append((zip_path, sha))
            size_mb = zip_path.stat().st_size / (1024 * 1024)
            print(f"[release:{kind}] built {zip_path} ({size_mb:.1f} MiB) sha256={sha}")
        sums_path = _write_sha256_sums(release_dir, built)
        print(f"[release] wrote checksums: {sums_path}")
        return 0

    gui_dir = args.gui_dir.resolve()
    exe_path = _download_mxu(gui_dir, gui_dir / EXE_NAME, force=bool(args.force_download))
    _sync_maafw(gui_dir)
    _link_dir(ROOT / "assets" / "resource", gui_dir / "resource")
    _link_dir(ROOT / "assets" / "locales", gui_dir / "locales")
    iface_path = _write_runtime_interface(
        gui_dir,
        python_exec=str((ROOT / ".venv" / "Scripts" / "python.exe").resolve()),
        agent_main=str((ROOT / "agent" / "main.py").resolve()),
        pretask_main=str((ROOT / "agent" / "pretask_launch.py").resolve()),
    )
    print(f"[gui] staged MXU {MXU_TAG}: exe={exe_path} interface={iface_path}")
    if args.stage_only or args.no_launch:
        return 0
    pid = _launch_exe(exe_path, gui_dir)
    print(f"[gui] launched {EXE_NAME} (pid={pid}) in {gui_dir}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
