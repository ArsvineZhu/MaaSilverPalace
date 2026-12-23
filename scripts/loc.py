"""LOC budget and per-layer breakdown gate for MaaSilverPalace Go runtime (modeled on Comfy-Workbench)."""

from __future__ import annotations

import argparse
import fnmatch
import json
import sys
import tomllib
from dataclasses import dataclass
from pathlib import Path
from typing import Literal, cast

ROOT = Path(__file__).resolve().parents[1]
DEFAULT_BUDGET_PATH = ROOT / "tools" / "loc-budget.toml"
BASELINE_PROD_LOC = 20453
SKIP_DIRS: frozenset[str] = frozenset(
    {".git", ".venv", "venv", "__pycache__", ".ruff_cache", "debug", "dist", ".toolchains"}
)

FileKind = Literal["prod", "test"]


@dataclass(frozen=True, slots=True)
class AreaSpec:
    name: str
    kind: FileKind
    limit: int
    globs: tuple[str, ...]


@dataclass(frozen=True, slots=True)
class BudgetConfig:
    prod_max: int
    test_ratio_min: float
    test_ratio_max: float
    areas: tuple[AreaSpec, ...]


def load_budget(path: Path = DEFAULT_BUDGET_PATH) -> BudgetConfig:
    raw = tomllib.loads(path.read_text(encoding="utf-8"))
    areas: list[AreaSpec] = []
    for name, spec in cast("dict[str, dict[str, object]]", raw.get("areas", {})).items():
        areas.append(
            AreaSpec(
                name=name,
                kind=cast("FileKind", spec["kind"]),
                limit=int(cast("int", spec["limit"])),
                globs=tuple(str(g) for g in cast("list[object]", spec["globs"])),
            )
        )
    return BudgetConfig(
        prod_max=int(raw["prod_max"]),
        test_ratio_min=float(raw.get("test_ratio_min", 0.15)),
        test_ratio_max=float(raw.get("test_ratio_max", 0.20)),
        areas=tuple(areas),
    )


def _is_test_path(rel: str) -> bool:
    return rel.startswith("tests/") or rel.endswith("_test.go")


def _count_sources(root: Path) -> dict[str, int]:
    counts: dict[str, int] = {}
    for top in ("cmd", "internal", "tools", "tests"):
        base = root / top
        if not base.is_dir():
            continue
        for f in sorted(base.rglob("*.go")):
            if any(part in SKIP_DIRS for part in f.parts):
                continue
            rel = f.relative_to(root).as_posix()
            counts[rel] = len(f.read_text(encoding="utf-8", errors="replace").splitlines())
    scripts_dir = root / "scripts"
    if scripts_dir.is_dir():
        for f in sorted(scripts_dir.rglob("*.py")):
            if any(part in SKIP_DIRS for part in f.parts):
                continue
            rel = f.relative_to(root).as_posix()
            counts[rel] = len(f.read_text(encoding="utf-8", errors="replace").splitlines())
    return counts


def _matches_any(rel: str, globs: tuple[str, ...]) -> bool:
    for g in globs:
        if g.endswith("/**") and rel.startswith(g[:-2]):
            return True
        if fnmatch.fnmatchcase(rel, g):
            return True
    return False


def evaluate(root: Path, cfg: BudgetConfig) -> dict[str, object]:
    counts = _count_sources(root)
    prod_files = {k: v for k, v in counts.items() if not _is_test_path(k)}
    test_files = {k: v for k, v in counts.items() if _is_test_path(k)}
    prod_lines = sum(prod_files.values())
    test_lines = sum(test_files.values())
    ratio = (test_lines / prod_lines) if prod_lines else 0.0

    area_rows: list[dict[str, object]] = []
    violations: list[str] = []
    for area in cfg.areas:
        pool = test_files if area.kind == "test" else prod_files
        matched = {k: v for k, v in pool.items() if _matches_any(k, area.globs)}
        lines = sum(matched.values())
        ok = lines <= area.limit
        area_rows.append(
            {
                "name": area.name,
                "kind": area.kind,
                "lines": lines,
                "files": len(matched),
                "limit": area.limit,
                "ok": ok,
            }
        )
        if not ok:
            violations.append(f"Area '{area.name}' exceeded limit: {lines} > {area.limit}")

    if prod_lines > cfg.prod_max:
        violations.append(
            f"Production LOC {prod_lines} > budget {cfg.prod_max} (baseline={BASELINE_PROD_LOC})"
        )
    if ratio < cfg.test_ratio_min:
        violations.append(
            f"Test LOC ratio {ratio * 100:.2f}% < minimum {cfg.test_ratio_min * 100:.1f}% "
            f"({test_lines} / {prod_lines})"
        )
    if ratio > cfg.test_ratio_max:
        violations.append(
            f"Test LOC ratio {ratio * 100:.2f}% > maximum {cfg.test_ratio_max * 100:.1f}% "
            f"({test_lines} / {prod_lines})"
        )

    return {
        "ok": not violations,
        "prod_lines": prod_lines,
        "prod_max": cfg.prod_max,
        "baseline_prod_loc": BASELINE_PROD_LOC,
        "delta_vs_baseline": prod_lines - BASELINE_PROD_LOC,
        "test_lines": test_lines,
        "test_ratio": round(ratio, 4),
        "test_ratio_min": cfg.test_ratio_min,
        "test_ratio_max": cfg.test_ratio_max,
        "areas": area_rows,
        "violations": violations,
    }


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Report and enforce MaaSilverPalace Go LOC budget.")
    parser.add_argument("--root", type=Path, default=ROOT)
    parser.add_argument("--config", type=Path, default=None)
    parser.add_argument("--budget", action="store_true", help="Fail if budget or test-ratio limits fail.")
    parser.add_argument("--json", action="store_true", dest="as_json")
    args = parser.parse_args(argv)

    root = args.root.resolve()
    cfg_path = args.config.resolve() if args.config else (root / "tools" / "loc-budget.toml")
    cfg = load_budget(cfg_path if cfg_path.is_file() else DEFAULT_BUDGET_PATH)
    report = evaluate(root, cfg)
    violations = cast("list[str]", report["violations"])

    if args.as_json:
        print(json.dumps(report, indent=2))
    else:
        delta = cast("int", report["delta_vs_baseline"])
        ratio_pct = cast("float", report["test_ratio"]) * 100
        print(
            f"Production LOC : {report['prod_lines']:,} / {report['prod_max']:,} "
            f"(Python baseline={BASELINE_PROD_LOC:,}, delta={delta:+,})"
        )
        print(
            f"Test LOC       : {report['test_lines']:,} "
            f"(ratio={ratio_pct:.2f}%, target={cfg.test_ratio_min * 100:.1f}%..{cfg.test_ratio_max * 100:.1f}%)"
        )
        print(f"\n{'Area':<22} {'Kind':<6} {'LOC':>8} {'Limit':>8} {'Files':>6} {'Status'}")
        for row in cast("list[dict[str, object]]", report["areas"]):
            status = "OK" if row["ok"] else "FAIL"
            print(
                f"{row['name']!s:<22} {row['kind']!s:<6} {row['lines']:>8,} "
                f"{row['limit']:>8,} {row['files']:>6} {status}"
            )
        if violations and args.budget:
            print("\nBudget violations:", file=sys.stderr)
            for msg in violations:
                print(f"  - {msg}", file=sys.stderr)

    return 1 if (args.budget and violations) else 0


if __name__ == "__main__":
    raise SystemExit(main())
