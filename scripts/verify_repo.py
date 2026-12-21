"""Unified verification runner for MaaSilverPalace (modeled on Comfy-Workbench/scripts/verify_repo.py)."""

from __future__ import annotations

import argparse
import json
import os
import subprocess
import sys
from concurrent.futures import Future, ThreadPoolExecutor, as_completed
from dataclasses import dataclass
from pathlib import Path
from time import perf_counter
from typing import Literal, cast, get_args

import jsonschema

ROOT = Path(__file__).resolve().parents[1]
Scope = Literal[
    "contracts",
    "archgate",
    "resgate",
    "schemas",
    "pipelines",
    "lint",
    "typecheck",
    "loc",
    "tests",
]
SCOPES = cast("tuple[Scope, ...]", get_args(Scope))


@dataclass(frozen=True, slots=True)
class CheckResult:
    name: str
    exit_code: int
    seconds: float
    output: str = ""

    def to_dict(self, *, verbose: bool) -> dict[str, object]:
        row: dict[str, object] = {
            "name": self.name,
            "exit_code": self.exit_code,
            "seconds": round(self.seconds, 3),
        }
        if self.output and (verbose or self.exit_code != 0):
            row["output"] = self.output
        return row


def run_cmd(
    name: str, args: list[str], cwd: Path = ROOT, *, env: dict[str, str] | None = None
) -> CheckResult:
    started = perf_counter()
    try:
        proc = subprocess.run(
            args,
            cwd=cwd,
            env={**os.environ, "PYTHONUTF8": "1", **(env or {})},
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            encoding="utf-8",
            errors="replace",
            check=False,
        )
    except OSError as exc:
        return CheckResult(name, 1, perf_counter() - started, str(exc))
    return CheckResult(name, proc.returncode, perf_counter() - started, proc.stdout.strip())


def _load_schema(path: Path) -> dict[str, object]:
    return cast("dict[str, object]", json.loads(path.read_text(encoding="utf-8")))


def _validate_doc(
    doc: object,
    schema: dict[str, object],
    label: str,
    errors: list[str],
) -> None:
    try:
        jsonschema.validate(instance=doc, schema=schema)
    except jsonschema.ValidationError as exc:
        errors.append(f"{label}: {exc.message}")


def _reassemble_combat_stages(combat_dir: Path) -> dict[str, object] | None:
    meta_path = combat_dir / "meta_and_categories.json"
    stages_dir = combat_dir / "stages"
    if not meta_path.is_file() or not stages_dir.is_dir():
        return None
    merged = cast("dict[str, object]", json.loads(meta_path.read_text(encoding="utf-8")))
    stages: list[object] = []
    for shard in sorted(stages_dir.glob("*.json")):
        part = json.loads(shard.read_text(encoding="utf-8"))
        if isinstance(part, dict) and isinstance(part.get("stages"), list):
            stages.extend(part["stages"])
        elif isinstance(part, list):
            stages.extend(part)
    merged["stages"] = stages
    return merged


def _reassemble_dict_shards(shard_dir: Path) -> dict[str, object] | None:
    if not shard_dir.is_dir():
        return None
    merged: dict[str, object] = {}
    for shard in sorted(shard_dir.glob("*.json")):
        part = json.loads(shard.read_text(encoding="utf-8"))
        if isinstance(part, dict):
            merged.update(part)
    return merged


def _reassemble_informants(inf_dir: Path) -> dict[str, object] | None:
    if not inf_dir.is_dir():
        return None
    schema_version: object = 1
    schema_ref: object = None
    items: list[object] = []
    for shard in sorted(inf_dir.glob("*.json")):
        part = json.loads(shard.read_text(encoding="utf-8"))
        if isinstance(part, dict):
            if "schema_version" in part:
                schema_version = part["schema_version"]
            if "$schema" in part and schema_ref is None:
                schema_ref = part["$schema"]
            if isinstance(part.get("informants"), list):
                items.extend(part["informants"])
        elif isinstance(part, list):
            items.extend(part)
    doc: dict[str, object] = {"schema_version": schema_version, "informants": items}
    if schema_ref is not None:
        doc["$schema"] = schema_ref
    return doc


def _check_schemas(root: Path) -> CheckResult:
    started = perf_counter()
    errors: list[str] = []
    schema_dir = root / "schemas"
    schemas: dict[str, dict[str, object]] = {}
    if schema_dir.is_dir():
        for sp in sorted(schema_dir.glob("*.schema.json")):
            try:
                schemas[sp.name] = _load_schema(sp)
            except (OSError, json.JSONDecodeError) as exc:
                errors.append(f"{sp.relative_to(root).as_posix()}: {exc}")

    checked = 0
    data_dir = root / "data"
    if data_dir.is_dir():
        combat_dir = data_dir / "combat"
        if combat_dir.is_dir() and "stamina_stages.schema.json" in schemas:
            try:
                merged = _reassemble_combat_stages(combat_dir)
                if merged is not None:
                    _validate_doc(merged, schemas["stamina_stages.schema.json"], "data/combat/*", errors)
                    checked += 1
            except (OSError, json.JSONDecodeError) as exc:
                errors.append(f"data/combat/*: {exc}")
        bounties_layout = data_dir / "bounties" / "layout.json"
        if bounties_layout.is_file() and "bounties.schema.json" in schemas:
            try:
                doc = json.loads(bounties_layout.read_text(encoding="utf-8"))
                _validate_doc(doc, schemas["bounties.schema.json"], "data/bounties/layout.json", errors)
                checked += 1
            except (OSError, json.JSONDecodeError) as exc:
                errors.append(f"data/bounties/layout.json: {exc}")
        hilbert_layout = data_dir / "hilbert" / "layout.json"
        if hilbert_layout.is_file() and "hilbert.schema.json" in schemas:
            try:
                doc = json.loads(hilbert_layout.read_text(encoding="utf-8"))
                _validate_doc(doc, schemas["hilbert.schema.json"], "data/hilbert/layout.json", errors)
                checked += 1
            except (OSError, json.JSONDecodeError) as exc:
                errors.append(f"data/hilbert/layout.json: {exc}")
        sg_dir = data_dir / "scarlet_gambit"
        if sg_dir.is_dir():
            for jf in sorted(sg_dir.glob("*.json")):
                sname = f"{jf.stem}.schema.json"
                if sname not in schemas:
                    continue
                try:
                    doc = json.loads(jf.read_text(encoding="utf-8"))
                    _validate_doc(doc, schemas[sname], jf.relative_to(root).as_posix(), errors)
                    checked += 1
                except (OSError, json.JSONDecodeError) as exc:
                    errors.append(f"{jf.relative_to(root).as_posix()}: {exc}")
            for sub_name, loader in (
                ("ui_layout", _reassemble_dict_shards),
                ("informants", _reassemble_informants),
            ):
                sname = f"{sub_name}.schema.json"
                if sname not in schemas:
                    continue
                try:
                    merged = loader(sg_dir / sub_name)
                    if merged is not None:
                        _validate_doc(merged, schemas[sname], f"data/scarlet_gambit/{sub_name}/*", errors)
                        checked += 1
                except (OSError, json.JSONDecodeError) as exc:
                    errors.append(f"data/scarlet_gambit/{sub_name}/*: {exc}")

    pipe_schema = schemas.get("maa_pipeline_v2.schema.json")
    asset_res = root / "assets" / "resource"
    if pipe_schema is not None and asset_res.is_dir():
        for pf in sorted(asset_res.rglob("pipeline/**/*.json")):
            rel = pf.relative_to(root).as_posix()
            try:
                doc = json.loads(pf.read_text(encoding="utf-8"))
                _validate_doc(doc, pipe_schema, rel, errors)
                checked += 1
            except (OSError, json.JSONDecodeError) as exc:
                errors.append(f"{rel}: {exc}")

    summary = (
        "\n".join(errors) if errors else f"{len(schemas)} schemas loaded, {checked} dataset/pipeline checks."
    )
    return CheckResult("schemas/validate", 1 if errors else 0, perf_counter() - started, summary)


def _check_pipelines(root: Path) -> CheckResult:
    started = perf_counter()
    asset_res = root / "assets" / "resource"
    pipes = sorted(asset_res.rglob("pipeline/**/*.json")) if asset_res.is_dir() else []
    all_nodes: set[str] = set()
    parsed: list[tuple[Path, dict[str, object]]] = []
    errors: list[str] = []
    for pf in pipes:
        try:
            doc = json.loads(pf.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError) as exc:
            errors.append(f"{pf.relative_to(root).as_posix()}: {exc}")
            continue
        if isinstance(doc, dict):
            parsed.append((pf, doc))
            all_nodes.update(k for k in doc if not k.startswith("$"))
    for pf, doc in parsed:
        rel = pf.relative_to(root).as_posix()
        for nname, ndata in doc.items():
            if nname.startswith("$") or not isinstance(ndata, dict):
                continue
            for field in ("next", "on_error"):
                raw = ndata.get(field)
                items = raw if isinstance(raw, list) else ([raw] if raw is not None else [])
                for item in items:
                    target = (
                        item
                        if isinstance(item, str)
                        else (item.get("name") if isinstance(item, dict) else None)
                    )
                    if not isinstance(target, str):
                        continue
                    while target.startswith("[JumpBack]"):
                        target = target[len("[JumpBack]") :]
                    if target.startswith("[Anchor]"):
                        continue
                    if target not in all_nodes:
                        errors.append(f"{rel}:{nname}.{field} -> missing node '{target}'")
    summary = (
        "\n".join(errors) if errors else f"{len(pipes)} pipeline files, {len(all_nodes)} nodes, 0 dangling."
    )
    return CheckResult("pipelines/dag", 1 if errors else 0, perf_counter() - started, summary)


def run_scope(scope: Scope, *, root: Path = ROOT) -> list[CheckResult]:
    py = sys.executable
    if scope == "contracts":
        out = [
            run_cmd(
                "contracts/interface-json",
                [py, "-m", "maasp.catalog.interface_compiler", "--check"],
                cwd=root,
                env={"PYTHONPATH": str(root / "src")},
            )
        ]
        if (root / "ARCHITECTURE_MAP.md").is_file():
            out.append(
                run_cmd("contracts/archmap", [py, "scripts/gen_architecture_map.py", "--check"], cwd=root)
            )
        return out
    if scope == "archgate":
        return [run_cmd("archgate/ag-01-05", [py, "scripts/archgate.py"], cwd=root)]
    if scope == "resgate":
        return [run_cmd("resgate/rg-01-04", [py, "scripts/resgate.py"], cwd=root)]
    if scope == "schemas":
        return [_check_schemas(root)]
    if scope == "pipelines":
        return [_check_pipelines(root)]
    if scope == "lint":
        return [
            run_cmd(
                "lint/ruff-check", [py, "-m", "ruff", "check", "src", "agent", "scripts", "tests"], cwd=root
            ),
            run_cmd(
                "lint/ruff-format",
                [py, "-m", "ruff", "format", "--check", "src", "agent", "scripts", "tests"],
                cwd=root,
            ),
        ]
    if scope == "typecheck":
        return [
            run_cmd("typecheck/basedpyright", [py, "-m", "basedpyright", "src", "agent", "scripts"], cwd=root)
        ]
    if scope == "loc":
        return [run_cmd("loc/budget", [py, "scripts/loc.py", "--budget"], cwd=root)]
    return [run_cmd("tests/pytest", [py, "-m", "pytest", "-m", "not live"], cwd=root)]


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="MaaSilverPalace unified repository verification gate.")
    parser.add_argument("scopes", nargs="*", metavar="SCOPE", help=", ".join(SCOPES))
    parser.add_argument("--root", type=Path, default=ROOT)
    parser.add_argument("--jobs", type=int, default=3)
    parser.add_argument(
        "--final", action="store_true", help="Run all governance scopes including tests and loc."
    )
    parser.add_argument("--json", action="store_true", dest="as_json")
    parser.add_argument("--verbose", action="store_true")
    args = parser.parse_args(argv)

    bad = [s for s in args.scopes if s not in SCOPES]
    if bad:
        parser.error(f"Unknown scope(s): {', '.join(bad)}")

    selected: list[Scope] = list(dict.fromkeys(args.scopes)) if args.scopes else list(SCOPES)
    if args.final:
        selected = list(SCOPES)

    root = args.root.resolve()
    started = perf_counter()
    by_scope: dict[Scope, list[CheckResult]] = {}
    with ThreadPoolExecutor(max_workers=max(1, min(int(args.jobs), len(selected)))) as pool:
        futs: dict[Future[list[CheckResult]], Scope] = {
            pool.submit(run_scope, s, root=root): s for s in selected
        }
        for fut in as_completed(futs):
            by_scope[futs[fut]] = fut.result()

    results = [r for s in selected for r in by_scope[s]]
    ok = all(r.exit_code == 0 for r in results)
    elapsed = round(perf_counter() - started, 3)

    if args.as_json:
        print(
            json.dumps(
                {
                    "ok": ok,
                    "seconds": elapsed,
                    "scopes": selected,
                    "checks": [r.to_dict(verbose=bool(args.verbose)) for r in results],
                },
                indent=2,
            )
        )
    else:
        for r in results:
            print(f"{'FAIL' if r.exit_code else 'PASS'} {r.name} ({r.seconds:.2f}s)")
            if r.output and (r.exit_code != 0 or args.verbose):
                print(r.output)
        print(f"{'All checks passed' if ok else 'Verification failed'} in {elapsed:.2f}s.")
    return 0 if ok else 1


if __name__ == "__main__":
    raise SystemExit(main())
