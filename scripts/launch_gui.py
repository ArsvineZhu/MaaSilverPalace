"""Stage and launch MaaSilverPalace inside the official MXU (PI v2) desktop GUI."""

from __future__ import annotations

import argparse
import json
import os
import shutil
import subprocess
import sys
import zipfile
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[1]
DEFAULT_GUI_DIR = ROOT / "dist" / "gui"
MXU_REPO = "MaaXYZ/MXU"
MXU_TAG = "v2.13.1"
MXU_ASSET = f"MXU-win-x86_64-{MXU_TAG}.zip"
EXE_NAME = "MaaSilverPalace.exe"
_PROJECT_DIR_PREFIX = "{PROJECT_DIR}/"


def _download_mxu(gui_dir: Path, *, force: bool) -> Path:
    exe_path = gui_dir / EXE_NAME
    if exe_path.is_file() and not force:
        return exe_path
    gui_dir.mkdir(parents=True, exist_ok=True)
    cache_dir = gui_dir / ".cache"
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
    return exe_path


def _sync_maafw(gui_dir: Path) -> Path:
    src_bin = ROOT / ".venv" / "Lib" / "site-packages" / "maa" / "bin"
    if not src_bin.is_dir():
        raise FileNotFoundError(f"MaaFramework bin directory not found: {src_bin}")
    dst_bin = gui_dir / "maafw"
    shutil.copytree(src_bin, dst_bin, dirs_exist_ok=True)
    agent_bin_src = ROOT / ".venv" / "Lib" / "site-packages" / "maa_agent_binary"
    if agent_bin_src.is_dir():
        shutil.copytree(agent_bin_src, dst_bin / "MaaAgentBinary", dirs_exist_ok=True)
    return dst_bin


def _link_resource_dir(gui_dir: Path) -> Path:
    src_res = ROOT / "assets" / "resource"
    dst_res = gui_dir / "resource"
    if dst_res.exists() or dst_res.is_symlink():
        if dst_res.resolve() == src_res.resolve():
            return dst_res
        if dst_res.is_dir() and not dst_res.is_symlink():
            subprocess.run(["cmd", "/c", "rmdir", str(dst_res)], check=True)
        else:
            dst_res.unlink()
    subprocess.run(["cmd", "/c", "mklink", "/J", str(dst_res), str(src_res)], check=True)
    return dst_res


def _write_runtime_interface(gui_dir: Path) -> Path:
    src_iface = ROOT / "assets" / "interface.json"
    doc: dict[str, Any] = json.loads(src_iface.read_text(encoding="utf-8"))
    venv_py = str((ROOT / ".venv" / "Scripts" / "python.exe").resolve())
    agent_main = str((ROOT / "agent" / "main.py").resolve())
    pretask_main = str((ROOT / "agent" / "pretask_launch.py").resolve())

    for res in doc.get("resource", []):
        if isinstance(res, dict) and isinstance(res.get("path"), list):
            res["path"] = [
                f"./{p[len(_PROJECT_DIR_PREFIX) :]}"
                if isinstance(p, str) and p.startswith(_PROJECT_DIR_PREFIX)
                else p
                for p in res["path"]
            ]

    doc["agent"] = {"child_exec": venv_py, "child_args": [agent_main]}
    if isinstance(doc.get("pretask"), list):
        for pt in doc["pretask"]:
            if isinstance(pt, dict):
                pt.pop("child_exec", None)
                pt.pop("child_args", None)
                pt["exec"] = venv_py
                pt["args"] = [pretask_main]

    out_path = gui_dir / "interface.json"
    out_path.write_text(json.dumps(doc, indent=2, ensure_ascii=False) + "\n", encoding="utf-8", newline="\n")
    return out_path


def _launch_exe(exe_path: Path, gui_dir: Path) -> int:
    flags = 0
    if sys.platform == "win32":
        flags = subprocess.DETACHED_PROCESS | subprocess.CREATE_NEW_PROCESS_GROUP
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
    parser = argparse.ArgumentParser(description="Stage and launch MaaSilverPalace MXU desktop GUI.")
    parser.add_argument("--gui-dir", type=Path, default=DEFAULT_GUI_DIR)
    parser.add_argument("--stage-only", action="store_true")
    parser.add_argument("--no-launch", action="store_true")
    parser.add_argument("--force-download", action="store_true")
    args = parser.parse_args(argv)

    gui_dir = args.gui_dir.resolve()
    exe_path = _download_mxu(gui_dir, force=bool(args.force_download))
    _sync_maafw(gui_dir)
    _link_resource_dir(gui_dir)
    iface_path = _write_runtime_interface(gui_dir)
    print(f"[gui] staged MXU {MXU_TAG}: exe={exe_path} interface={iface_path}")
    if args.stage_only or args.no_launch:
        return 0
    pid = _launch_exe(exe_path, gui_dir)
    print(f"[gui] launched {EXE_NAME} (pid={pid}) in {gui_dir}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
