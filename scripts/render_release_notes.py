"""Render MAA-style stable release notes & incremental beta notes, compute SemVer/beta versions, and validate CHANGELOG.md."""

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
BETA_TAG_RE = re.compile(r"^v?(\d+)\.(\d+)\.(\d+)-(?:beta|nightly)\.(\d{8})\.(\d{4})$")
CONVENTIONAL_RE = re.compile(r"^([a-zA-Z]+(?:,[a-zA-Z]+)*)(?:\(([^)]+)\))?!?:\s*(.+)$")

PRIMARY_COMMIT_TYPES: frozenset[str] = frozenset({"feat", "fix", "perf", "refactor"})
SCOPE_LABELS: dict[str, str] = {
    "scarlet-gambit": "红藤秘弈",
    "coffeehouse": "咖啡工坊",
    "combat": "战斗",
    "c3": "3C 导航",
    "hilbert": "希尔伯特旅馆",
    "bounties": "悬赏缉录",
    "dailies": "日常",
    "gifting": "同谋赠礼",
    "tradeport": "银河商港",
    "ariadne": "界面导航",
    "platform": "平台与启动",
    "pipeline": "管线",
    "interface": "界面选项",
    "workspace": "本地工作区",
    "release": "发布流水线",
    "launcher": "启动器",
    "cli": "命令行",
    "domains": "业务域",
    "governance": "工程治理",
    "maa-ecosystem": "MAA 生态",
    "docs": "文档",
    "templates": "模板",
}


def read_base_version(root: Path) -> str:
    data = tomllib.loads((root / "pyproject.toml").read_text(encoding="utf-8"))
    project = data.get("project")
    if not isinstance(project, dict) or not isinstance(project.get("version"), str):
        raise ValueError("pyproject.toml missing [project].version")
    return str(project["version"]).strip()


def _git_tags(root: Path) -> list[str]:
    proc = subprocess.run(
        ["git", "tag", "--list"],
        cwd=root,
        capture_output=True,
        encoding="utf-8",
        errors="replace",
        check=True,
    )
    return [line.strip() for line in proc.stdout.splitlines() if line.strip()]


def read_latest_semver(root: Path) -> str:
    """读取仓库最新正式语义版本（N.N.N），取 git 正式标签与 pyproject.toml 中的较高者。"""
    best: tuple[int, int, int] | None = None
    for candidate in (*_git_tags(root), read_base_version(root)):
        m = STABLE_SEMVER_RE.match(candidate)
        if not m:
            continue
        ver = (int(m.group(1)), int(m.group(2)), int(m.group(3)))
        if best is None or ver > best:
            best = ver
    if best is not None:
        return f"{best[0]}.{best[1]}.{best[2]}"
    return read_base_version(root)


def find_previous_tag(root: Path, *, current_version: str, channel: str) -> str | None:
    """查找用于生成增量对比的上一个基准 Tag：正式版对比上一正式版；公测版对比上一公测版或正式版。"""
    tags = [t for t in _git_tags(root) if t != current_version]
    stable: list[tuple[tuple[int, int, int], str]] = []
    betas: list[tuple[tuple[int, int, int, int, int], str]] = []
    for tag in tags:
        if m := STABLE_SEMVER_RE.match(tag):
            stable.append(((int(m.group(1)), int(m.group(2)), int(m.group(3))), tag))
        elif bm := BETA_TAG_RE.match(tag):
            key = (
                int(bm.group(1)),
                int(bm.group(2)),
                int(bm.group(3)),
                int(bm.group(4)),
                int(bm.group(5)),
            )
            betas.append((key, tag))

    if channel == "stable":
        if not stable:
            return None
        stable.sort(reverse=True)
        return stable[0][1]

    betas.sort(reverse=True)
    stable.sort(reverse=True)
    # A formal release supersedes all Beta builds of that version or earlier.
    if betas and (not stable or betas[0][0][:3] > stable[0][0]):
        return betas[0][1]
    if stable:
        return stable[0][1]
    return None


def compute_next_version(root: Path) -> str:
    """生成兼容 MXU 自动更新与 MirrorChyan / SemVer 2.0.0 规范的测试版版本号：<待发布版本>-beta.<YYYYMMDD>.<4位递增尾号>。"""
    tags = _git_tags(root)
    base = read_latest_semver(root)
    bm = STABLE_SEMVER_RE.match(base)
    if bm and base not in tags and f"v{base}" not in tags:
        # pyproject already declares the pending release; do not advance it again.
        next_base = base
    elif bm:
        major, minor, patch = int(bm.group(1)), int(bm.group(2)), int(bm.group(3))
        next_base = "1.0.0" if major < 1 else f"{major}.{minor}.{patch + 1}"
    else:
        next_base = "1.0.0"

    now_cst = datetime.now(UTC).astimezone(CST)
    ymd = now_cst.strftime("%Y%m%d")
    # 1000..9639：当日北京时间每 10 秒递增一次，恒为无前导零的 4 位整数，严格符合 SemVer 2.0.0 与 MirrorChyan 排序规则。
    secs_today = now_cst.hour * 3600 + now_cst.minute * 60 + now_cst.second
    tail = 1000 + secs_today // 10

    pattern = re.compile(rf"^{re.escape(next_base)}-beta\.{ymd}\.(\d{{4}})$")
    for tag in tags:
        m = pattern.match(tag)
        if m:
            tail = max(tail, int(m.group(1)) + 1)
    return f"{next_base}-beta.{ymd}.{tail:04d}"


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


def _extract_version_body(root: Path, version: str) -> str:
    sections = _parse_sections((root / "CHANGELOG.md").read_text(encoding="utf-8"))
    for header, body in sections:
        if header == version or header.startswith((f"{version} ", f"{version}(")):
            if not any(line.strip().startswith("- ") for line in body.splitlines()):
                raise ValueError(f"CHANGELOG.md section '{header}' contains no entries")
            return body
    raise ValueError(f"CHANGELOG.md missing section for version '{version}'")


def _format_scope_prefix(raw_scope: str | None) -> str:
    if not raw_scope:
        return ""
    parts = [p.strip() for p in re.split(r"[,/]", raw_scope) if p.strip()]
    mapped = [SCOPE_LABELS.get(p.lower(), p) for p in parts]
    # 去重保序
    uniq: list[str] = []
    for item in mapped:
        if item not in uniq:
            uniq.append(item)
    return " / ".join(uniq)


def build_beta_summary(
    root: Path,
    version: str,
    prev_tag: str | None,
    *,
    max_highlights: int = 10,
) -> tuple[str, str]:
    """仅从上次基准 Tag 到 HEAD 提取本次公测版增量改动要点与统计摘要。"""
    cmd = ["git", "log", "--no-merges", "--pretty=format:%H\x1f%an\x1f%s"]
    if prev_tag:
        cmd.append(f"{prev_tag}..HEAD")
    else:
        cmd.extend(["-n", "12", "HEAD"])
    proc = subprocess.run(
        cmd,
        cwd=root,
        capture_output=True,
        encoding="utf-8",
        errors="replace",
        check=True,
    )
    commits: list[tuple[str, str, str]] = []
    for line in proc.stdout.splitlines():
        parts = line.split("\x1f")
        if len(parts) == 3:
            commits.append((parts[0], parts[1].strip(), parts[2].strip()))

    primary: list[str] = []
    secondary_count = 0
    authors: set[str] = set()
    for _, author, subject in commits:
        if author:
            authors.add(author)
        m = CONVENTIONAL_RE.match(subject)
        if m:
            ctypes = {t.strip().lower() for t in m.group(1).split(",") if t.strip()}
            scope = _format_scope_prefix(m.group(2))
            desc = m.group(3).strip()
            bullet = f"- **{scope}**：{desc}" if scope else f"- {desc}"
            if ctypes & PRIMARY_COMMIT_TYPES:
                primary.append(bullet)
            else:
                secondary_count += 1
        else:
            primary.append(f"- {subject}")

    shown = primary[:max_highlights]
    extra_primary = max(0, len(primary) - len(shown))
    hidden_total = secondary_count + extra_primary

    if not shown:
        if commits:
            shown = [f"- {commits[0][2]}"]
            hidden_total = max(0, len(commits) - 1)
        else:
            shown = ["- 本次构建无新增代码提交（定时/手动重新构建）。"]

    highlights_md = "\n".join(shown)
    summary_parts: list[str] = []
    if hidden_total > 0:
        summary_parts.append(f"**另有 {hidden_total} 项文档、测试与工程细节改进。**")

    total_commits = len(commits)
    contrib_count = max(len(authors), 1)
    if prev_tag:
        compare_url = f"{REPO_URL}/compare/{prev_tag}...{version}"
        summary_parts.append(
            f"[共 {total_commits} 项改动，来自 {contrib_count} 位贡献者 · 查看对比]({compare_url})"
        )
    else:
        summary_parts.append(
            f"共 {total_commits} 项改动，来自 {contrib_count} 位贡献者 · [标签页]({REPO_URL}/releases/tag/{version})"
        )
    return highlights_md, "\n\n".join(summary_parts)


def _format_mb(path: Path) -> str:
    return f"{path.stat().st_size / (1024 * 1024):.1f} MB"


def render_release_notes(
    root: Path,
    version: str,
    dist_dir: Path,
    prev_tag: str | None,
    out_path: Path,
    *,
    beta: bool = False,
) -> None:
    win_online = dist_dir / f"MaaSilverPalace-win-x86_64-{version}-online.zip"
    win_full = dist_dir / f"MaaSilverPalace-win-x86_64-{version}.zip"
    linux_full = dist_dir / f"MaaSilverPalace-linux-x86_64-{version}.zip"
    macos_full = dist_dir / f"MaaSilverPalace-macos-arm64-{version}.zip"
    sums_file = dist_dir / "SHA256SUMS.txt"
    required_files = [win_online, win_full, linux_full, sums_file]
    for required in required_files:
        if not required.is_file():
            raise FileNotFoundError(f"Missing release artifact: {required}")

    resolved_prev = prev_tag or find_previous_tag(
        root,
        current_version=version,
        channel="beta" if beta else "stable",
    )
    base_dl = f"{REPO_URL}/releases/download/{version}"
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
        "{{MACOS_FULL_SIZE}}": _format_mb(macos_full) if macos_full.is_file() else "",
        "{{SUMS_URL}}": f"{base_dl}/{sums_file.name}",
    }

    if beta:
        highlights_md, summary_line = build_beta_summary(root, version, resolved_prev)
        template = (root / "docs" / "templates" / "BETA_NOTES.md").read_text(encoding="utf-8")
        replacements["{{BUILD_DATE}}"] = datetime.now(UTC).astimezone(CST).strftime("%Y-%m-%d %H:%M UTC+8")
        replacements["{{BETA_HIGHLIGHTS}}"] = highlights_md
        replacements["{{BETA_SUMMARY_LINE}}"] = summary_line
        replacements["{{MACOS_ROW}}"] = (
            f"| **macOS Apple Silicon** | [macOS 完整版]({base_dl}/{macos_full.name}) | {_format_mb(macos_full)} |"
            if macos_full.is_file()
            else "| **macOS Apple Silicon** | 构建完成后提供 | — |"
        )
    else:
        body = _extract_version_body(root, version)
        compare_line = (
            f"**Full Changelog**: {REPO_URL}/compare/{resolved_prev}...{version}"
            if resolved_prev
            else f"**Release Tag**: {REPO_URL}/releases/tag/{version}"
        )
        template = (root / "docs" / "templates" / "RELEASE_NOTES.md").read_text(encoding="utf-8")
        replacements["{{CHANGELOG_BODY}}"] = body
        replacements["{{COMPARE_LINE}}"] = compare_line
        replacements["{{MACOS_ROW}}"] = (
            f"| **macOS Apple Silicon** | [下载 macOS 完整版]({base_dl}/{macos_full.name}) | {_format_mb(macos_full)} | 解压后运行 `./MaaSilverPalace` |"
            if macos_full.is_file()
            else "| **macOS Apple Silicon** | 构建完成后提供 | — | 构建完成后补充 macOS 完整包与校验值 |"
        )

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
    parser.add_argument("--beta", action="store_true", help="Render incremental beta notes")
    parser.add_argument("--preview-beta", action="store_true", help="Print incremental beta highlights")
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
    if args.preview_beta:
        ver = str(args.version) or compute_next_version(root)
        prev = (
            str(args.prev_tag)
            if args.prev_tag
            else find_previous_tag(root, current_version=ver, channel="beta")
        )
        hl, sm = build_beta_summary(root, ver, prev)
        print(f"{ver} (prev={prev})\n{hl}\n\n{sm}")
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
        beta=bool(args.beta),
    )
    print(f"Wrote release notes to {args.out}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
