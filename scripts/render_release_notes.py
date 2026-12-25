"""Render MAA-style GitHub release notes from CHANGELOG.md, compute SemVer/nightly versions, and validate changelog format."""

from __future__ import annotations

import argparse
import re
import subprocess
import sys
import tomllib
from datetime import UTC, datetime, timedelta, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
REPO_URL = "https://github.com/ArsvineZhu/MaaSilverPalace"
ALLOWED_CATEGORIES: frozenset[str] = frozenset(
    {
        "代码重构 | Refactor",
        "新增 | New",
        "改进 | Improved",
        "修复 | Fixed",
        "其他 | Other",
    }
)
CST = timezone(timedelta(hours=8))


STABLE_SEMVER_RE = re.compile(r"^v?(\d+)\.(\d+)\.(\d+)$")


def read_base_version(root: Path) -> str:
    data = tomllib.loads((root / "pyproject.toml").read_text(encoding="utf-8"))
    project = data.get("project")
    if not isinstance(project, dict) or not isinstance(project.get("version"), str):
        raise ValueError("pyproject.toml missing [project].version")
    return str(project["version"]).strip()


def read_latest_semver(root: Path) -> str:
    """读取仓库最新正式语义版本（N.N.N），尚未发布正式版时默认回退至 pyproject.toml（0.1.0）。"""
    proc = subprocess.run(
        ["git", "tag", "--list"],
        cwd=root,
        capture_output=True,
        encoding="utf-8",
        errors="replace",
        check=True,
    )
    best: tuple[int, int, int] | None = None
    for line in proc.stdout.splitlines():
        m = STABLE_SEMVER_RE.match(line.strip())
        if not m:
            continue
        ver = (int(m.group(1)), int(m.group(2)), int(m.group(3)))
        if best is None or ver > best:
            best = ver
    if best is not None:
        return f"{best[0]}.{best[1]}.{best[2]}"
    return read_base_version(root)


def compute_next_version(root: Path) -> str:
    """生成符合 MirrorChyan / SemVer 2.0.0 规范的 nightly 版本号：<N.N.N>-nightly.<YYYYMMDD>.<4位递增尾号>。"""
    base = read_latest_semver(root)
    now_cst = datetime.now(UTC).astimezone(CST)
    ymd = now_cst.strftime("%Y%m%d")
    # 1000..9639：当日北京时间每 10 秒递增一次，恒为无前导零的 4 位整数，严格符合 SemVer 2.0.0 与 MirrorChyan 排序规则。
    secs_today = now_cst.hour * 3600 + now_cst.minute * 60 + now_cst.second
    tail = 1000 + secs_today // 10

    pattern = re.compile(rf"^{re.escape(base)}-nightly\.{ymd}\.(\d{{4}})$")
    proc = subprocess.run(
        ["git", "tag", "--list"],
        cwd=root,
        capture_output=True,
        encoding="utf-8",
        errors="replace",
        check=True,
    )
    for line in proc.stdout.splitlines():
        m = pattern.match(line.strip())
        if m:
            tail = max(tail, int(m.group(1)) + 1)
    return f"{base}-nightly.{ymd}.{tail:04d}"


def _parse_sections(text: str) -> list[tuple[str, str]]:
    sections: list[tuple[str, str]] = []
    cur_header: str | None = None
    cur_lines: list[str] = []
    for line in text.splitlines():
        if line.startswith("## "):
            if cur_header is not None:
                sections.append((cur_header, "\n".join(cur_lines).strip()))
            cur_header = line[3:].strip()
            cur_lines = []
        elif cur_header is not None:
            cur_lines.append(line)
    if cur_header is not None:
        sections.append((cur_header, "\n".join(cur_lines).strip()))
    return sections


def check_changelog(root: Path) -> list[str]:
    path = root / "CHANGELOG.md"
    if not path.is_file():
        return ["CHANGELOG.md missing"]
    sections = _parse_sections(path.read_text(encoding="utf-8"))
    if not sections:
        return ["CHANGELOG.md contains no '## ' version sections"]
    errors: list[str] = []
    if sections[0][0] != "[Unreleased]":
        errors.append("CHANGELOG.md must start with '## [Unreleased]'")

    released = [(h, b) for h, b in sections if h != "[Unreleased]"]
    if not released:
        errors.append("CHANGELOG.md must contain at least one released version section")
        return errors

    for header, body in released:
        cur_cat: str | None = None
        valid_cats = 0
        bullets = 0
        for raw in body.splitlines():
            line = raw.strip()
            if line.startswith("### "):
                cat = line[4:].strip()
                if cat not in ALLOWED_CATEGORIES:
                    errors.append(f"CHANGELOG.md '{header}' has unknown category '{cat}'")
                    cur_cat = None
                else:
                    cur_cat = cat
                    valid_cats += 1
            elif line.startswith("- ") and cur_cat is not None:
                bullets += 1
        if valid_cats == 0:
            errors.append(f"CHANGELOG.md '{header}' has no valid MAA category heading")
        if bullets == 0:
            errors.append(f"CHANGELOG.md '{header}' has no bullet entries")
    return errors


def _extract_version_body(root: Path, version: str, *, allow_unreleased: bool = False) -> str:
    sections = _parse_sections((root / "CHANGELOG.md").read_text(encoding="utf-8"))
    for header, body in sections:
        if header == version or header.startswith((f"{version} ", f"{version}(")):
            if not any(line.strip().startswith("- ") for line in body.splitlines()):
                raise ValueError(f"CHANGELOG.md section '{header}' contains no entries")
            return body
    if allow_unreleased:
        for header, body in sections:
            if header == "[Unreleased]" and any(line.strip().startswith("- ") for line in body.splitlines()):
                return body
        return "- 夜间自动构建版本，详见本次提交对比记录。"
    raise ValueError(f"CHANGELOG.md missing section for version '{version}'")


def _format_mb(path: Path) -> str:
    return f"{path.stat().st_size / (1024 * 1024):.1f} MB"


def render_release_notes(
    root: Path,
    version: str,
    dist_dir: Path,
    prev_tag: str | None,
    out_path: Path,
    *,
    allow_unreleased: bool = False,
) -> None:
    body = _extract_version_body(root, version, allow_unreleased=allow_unreleased)
    win_online = dist_dir / f"MaaSilverPalace-win-x86_64-{version}-online.zip"
    win_full = dist_dir / f"MaaSilverPalace-win-x86_64-{version}.zip"
    linux_full = dist_dir / f"MaaSilverPalace-linux-x86_64-{version}.zip"
    macos_full = dist_dir / f"MaaSilverPalace-macos-arm64-{version}.zip"
    sums_file = dist_dir / "SHA256SUMS.txt"
    for required in (win_online, win_full, linux_full, macos_full, sums_file):
        if not required.is_file():
            raise FileNotFoundError(f"Missing release artifact: {required}")

    base_dl = f"{REPO_URL}/releases/download/{version}"
    compare_line = (
        f"**Full Changelog**: {REPO_URL}/compare/{prev_tag}...{version}"
        if prev_tag
        else f"**Release Tag**: {REPO_URL}/releases/tag/{version}"
    )
    template = (root / "docs" / "templates" / "RELEASE_NOTES.md").read_text(encoding="utf-8")
    replacements = {
        "{{VERSION}}": version,
        "{{REPO_URL}}": REPO_URL,
        "{{WIN_ONLINE_URL}}": f"{base_dl}/{win_online.name}",
        "{{WIN_ONLINE_SIZE}}": _format_mb(win_online),
        "{{WIN_FULL_URL}}": f"{base_dl}/{win_full.name}",
        "{{WIN_FULL_SIZE}}": _format_mb(win_full),
        "{{LINUX_FULL_URL}}": f"{base_dl}/{linux_full.name}",
        "{{LINUX_FULL_SIZE}}": _format_mb(linux_full),
        "{{MACOS_FULL_URL}}": f"{base_dl}/{macos_full.name}",
        "{{MACOS_FULL_SIZE}}": _format_mb(macos_full),
        "{{SUMS_URL}}": f"{base_dl}/{sums_file.name}",
        "{{CHANGELOG_BODY}}": body,
        "{{COMPARE_LINE}}": compare_line,
    }
    rendered = template
    for key, val in replacements.items():
        rendered = rendered.replace(key, val)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(rendered, encoding="utf-8", newline="\n")


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Manage MaaSilverPalace versions, changelog, and releases.")
    parser.add_argument("--root", type=Path, default=ROOT)
    parser.add_argument("--next-version", action="store_true")
    parser.add_argument("--latest-semver", action="store_true")
    parser.add_argument("--check-changelog", action="store_true")
    parser.add_argument("--allow-unreleased", action="store_true")
    parser.add_argument("--version", default="")
    parser.add_argument("--dist-dir", type=Path, default=None)
    parser.add_argument("--prev-tag", default=None)
    parser.add_argument("--out", type=Path, default=None)
    args = parser.parse_args(argv)

    root = args.root.resolve()
    if args.latest_semver:
        print(read_latest_semver(root))
        return 0
    if args.next_version:
        print(compute_next_version(root))
        return 0
    if args.check_changelog:
        errs = check_changelog(root)
        if errs:
            for e in errs:
                print(e, file=sys.stderr)
            return 1
        print("CHANGELOG format valid.")
        return 0
    if not args.version or args.dist_dir is None or args.out is None:
        parser.error("Render mode requires --version, --dist-dir, and --out.")
    render_release_notes(
        root=root,
        version=str(args.version),
        dist_dir=args.dist_dir.resolve(),
        prev_tag=str(args.prev_tag) if args.prev_tag else None,
        out_path=args.out.resolve(),
        allow_unreleased=bool(args.allow_unreleased),
    )
    print(f"Wrote release notes to {args.out}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
