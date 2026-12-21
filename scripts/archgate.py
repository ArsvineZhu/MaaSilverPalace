"""AST architecture & hygiene gate for MaaSilverPalace (AG-01..AG-05).

Rules:
  AG-01  Strict 5-layer downward DAG (platform:0 <- vision:1, c3:1 <- ariadne:2
         <- domains:3 <- catalog:4, host:4, cli:4), zero sibling-domain imports,
         external packages import only domain root `maasp.domains.<d>`, and
         L2/L3 cannot import `maa.tasker` directly (use maasp.vision/platform).
  AG-02  Pragmatic naming: allow `common.json` and module-internal `common.py`/
         `shared.py`; ban root cross-layer `src/maasp/utils/` or `helpers/`
         packages and ban `legacy`, `compat`, `shim`, `*_old`, `*_bak`.
  AG-03  Capability confinement: `ctypes`/`winreg`/`subprocess` only in
         `src/maasp/platform/` or `scripts/`; `maa.agent.agent_server` only in
         `src/maasp/host/` or `agent/main.py`.
  AG-04  Type/config hygiene: zero type/pyright ignore comments in
         `src/`, `agent/`, `scripts/`, `tests/`; zero shadow numeric defaults in
         `c3`, `ariadne`, `domains` matching registered `config/registry.toml` keys.
  AG-05  Hard `.py` file length cap <= 700 LOC (zero waivers for Python source).
"""

from __future__ import annotations

import argparse
import ast
import json
import re
import sys
import tomllib
from dataclasses import dataclass
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]

LAYER_OF: dict[str, int] = {
    "platform": 0,
    "vision": 1,
    "c3": 1,
    "ariadne": 2,
    "domains": 3,
    "catalog": 4,
    "host": 4,
    "cli": 4,
}
BANNED_ROOT_PACKAGES: frozenset[str] = frozenset({"utils", "helpers"})
BANNED_NAME_RE = re.compile(r"(?:^|_)(?:legacy|compat|shim)(?:_|$)|_(?:old|bak)$")
TYPE_IGNORE_RE = re.compile(r"#\s*(?:type|pyright)\s*:\s*ignore\b")
PRIVILEGED_MODS: frozenset[str] = frozenset({"ctypes", "winreg", "subprocess"})
MAX_PY_LOC = 700


@dataclass(frozen=True, slots=True)
class Violation:
    rule: str
    path: str
    line: int
    message: str

    def format(self) -> str:
        return f"[{self.rule}] {self.path}:{self.line}: {self.message}"


def _rel(root: Path, path: Path) -> str:
    return path.relative_to(root).as_posix()


def _domain_key(parts: tuple[str, ...]) -> str | None:
    if len(parts) < 3 or parts[0] != "maasp" or parts[1] != "domains":
        return None
    if parts[2] == "minigames" and len(parts) >= 4:
        return f"minigames.{parts[3]}"
    return parts[2]


def _src_layer(rel: str) -> tuple[str | None, int | None, str | None]:
    parts = Path(rel).with_suffix("").parts
    if len(parts) < 3 or parts[0] != "src" or parts[1] != "maasp":
        return None, None, None
    pkg = parts[2]
    layer = LAYER_OF.get(pkg)
    dom = _domain_key(("maasp", *parts[2:])) if pkg == "domains" else None
    return pkg, layer, dom


def _iter_imports(tree: ast.AST, rel: str) -> list[tuple[int, str]]:
    found: list[tuple[int, str]] = []
    pkg_parts = list(Path(rel).with_suffix("").parts)
    if pkg_parts and pkg_parts[0] == "src":
        pkg_parts = pkg_parts[1:]
    if pkg_parts and pkg_parts[-1] == "__init__":
        pkg_parts = pkg_parts[:-1]
    base_pkg = pkg_parts[:-1] if not rel.endswith("__init__.py") else pkg_parts

    for node in ast.walk(tree):
        if isinstance(node, ast.Import):
            for alias in node.names:
                found.append((node.lineno, alias.name))
        elif isinstance(node, ast.ImportFrom):
            if node.level > 0:
                anchor = base_pkg[: max(0, len(base_pkg) - (node.level - 1))]
                full = ".".join([*anchor, node.module]) if node.module else ".".join(anchor)
            else:
                full = node.module or ""
            found.append((node.lineno, full))
    return found


def _load_registered_config_keys(root: Path) -> set[str]:
    cfg_path = root / "config" / "registry.toml"
    if not cfg_path.is_file():
        return set()
    data = tomllib.loads(cfg_path.read_text(encoding="utf-8"))
    keys: set[str] = set()

    def _walk(node: object) -> None:
        if isinstance(node, dict):
            for k, v in node.items():
                if isinstance(k, str):
                    keys.add(k)
                    _walk(v)

    _walk(data)
    return keys


def _check_ag01_imports(
    rel: str,
    pkg: str | None,
    layer: int | None,
    my_dom: str | None,
    imports: list[tuple[int, str]],
) -> list[Violation]:
    out: list[Violation] = []
    for lineno, mod in imports:
        if not mod:
            continue
        if layer in {2, 3} and (mod == "maa.tasker" or mod.startswith("maa.tasker.")):
            out.append(
                Violation(
                    "AG-01", rel, lineno, f"L{layer} cannot import raw '{mod}'; use maasp.vision/platform."
                )
            )
        if not mod.startswith("maasp."):
            continue
        parts = tuple(mod.split("."))
        if len(parts) < 2:
            continue
        tgt_pkg = parts[1]
        tgt_layer = LAYER_OF.get(tgt_pkg)
        if layer is not None and tgt_layer is not None and tgt_layer > layer:
            out.append(
                Violation(
                    "AG-01", rel, lineno, f"Upward import L{layer} ({pkg}) -> L{tgt_layer} ({tgt_pkg})."
                )
            )
        if tgt_pkg == "domains":
            tgt_dom = _domain_key(parts)
            if my_dom is not None and tgt_dom is not None and tgt_dom != my_dom:
                out.append(
                    Violation("AG-01", rel, lineno, f"Sibling-domain import '{my_dom}' -> '{tgt_dom}'.")
                )
            if my_dom is None and tgt_dom is not None:
                depth = len(tgt_dom.split(".")) + 2
                if len(parts) > depth:
                    root_mod = ".".join(parts[:depth])
                    out.append(
                        Violation(
                            "AG-01",
                            rel,
                            lineno,
                            f"External import into domain internals '{mod}'; import '{root_mod}'.",
                        )
                    )
    return out


def _check_ag02_naming(rel: str, root: Path) -> list[Violation]:
    out: list[Violation] = []
    parts = Path(rel).parts
    if len(parts) >= 3 and parts[0] == "src" and parts[1] == "maasp":
        top = parts[2]
        if top in BANNED_ROOT_PACKAGES and (root / "src" / "maasp" / top).is_dir():
            out.append(Violation("AG-02", rel, 1, f"Banned cross-layer root package 'src/maasp/{top}/'."))
    stem = Path(rel).stem
    if BANNED_NAME_RE.search(stem):
        out.append(
            Violation(
                "AG-02", rel, 1, f"Banned filename pattern '{Path(rel).name}' (legacy/compat/shim/_old/_bak)."
            )
        )
    return out


def _check_ag03_confinement(rel: str, imports: list[tuple[int, str]]) -> list[Violation]:
    out: list[Violation] = []
    allow_priv = rel.startswith(("src/maasp/platform/", "scripts/"))
    allow_agent = rel.startswith("src/maasp/host/") or rel == "agent/main.py"
    for lineno, mod in imports:
        top = mod.split(".", 1)[0]
        if top in PRIVILEGED_MODS and not allow_priv:
            out.append(
                Violation("AG-03", rel, lineno, f"'{top}' restricted to src/maasp/platform/ or scripts/.")
            )
        if (mod == "maa.agent.agent_server" or mod.startswith("maa.agent.agent_server.")) and not allow_agent:
            out.append(
                Violation(
                    "AG-03",
                    rel,
                    lineno,
                    "'maa.agent.agent_server' restricted to src/maasp/host/ or agent/main.py.",
                )
            )
    return out


def _check_ag04_hygiene(
    rel: str,
    text: str,
    tree: ast.AST,
    pkg: str | None,
    reg_keys: set[str],
) -> list[Violation]:
    out: list[Violation] = []
    import io
    import tokenize

    try:
        tokens = tokenize.generate_tokens(io.StringIO(text).readline)
        for tok_type, tok_str, (lineno, _), _, _ in tokens:
            if tok_type == tokenize.COMMENT and TYPE_IGNORE_RE.search(tok_str):
                out.append(Violation("AG-04", rel, lineno, "Forbidden type/pyright ignore comment."))
    except tokenize.TokenError:
        for idx, line in enumerate(text.splitlines(), start=1):
            if TYPE_IGNORE_RE.search(line):
                out.append(Violation("AG-04", rel, idx, "Forbidden type/pyright ignore comment."))
    if pkg in {"c3", "ariadne", "domains"} and reg_keys:
        for node in ast.walk(tree):
            if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
                args = node.args
                pairs = list(zip(args.args[-len(args.defaults) :], args.defaults, strict=False))
                pairs.extend(
                    (kw, d) for kw, d in zip(args.kwonlyargs, args.kw_defaults, strict=False) if d is not None
                )
                for arg, default in pairs:
                    if (
                        arg.arg in reg_keys
                        and isinstance(default, ast.Constant)
                        and isinstance(default.value, (int, float))
                        and not isinstance(default.value, bool)
                    ):
                        out.append(
                            Violation(
                                "AG-04",
                                rel,
                                node.lineno,
                                f"Shadow numeric default for registered config key '{arg.arg}' in {node.name}().",
                            )
                        )
    return out


def run_archgate(root: Path = ROOT) -> list[Violation]:
    violations: list[Violation] = []
    reg_keys = _load_registered_config_keys(root)
    scan_dirs = ("src", "agent", "scripts", "tests")
    seen_banned_dirs: set[str] = set()
    for top in scan_dirs:
        base = root / top
        if not base.is_dir():
            continue
        for path in sorted(base.rglob("*.py")):
            if "__pycache__" in path.parts:
                continue
            rel = _rel(root, path)
            text = path.read_text(encoding="utf-8", errors="replace")
            line_count = len(text.splitlines())
            if line_count > MAX_PY_LOC:
                violations.append(
                    Violation("AG-05", rel, line_count, f"File length {line_count} > {MAX_PY_LOC} LOC cap.")
                )
            try:
                tree = ast.parse(text, filename=rel)
            except SyntaxError as exc:
                violations.append(Violation("AG-00", rel, exc.lineno or 1, f"Syntax error: {exc.msg}"))
                continue
            pkg, layer, my_dom = _src_layer(rel)
            imports = _iter_imports(tree, rel)
            if top == "src":
                violations.extend(_check_ag01_imports(rel, pkg, layer, my_dom, imports))
                v2 = _check_ag02_naming(rel, root)
                for item in v2:
                    key = f"{item.rule}:{item.message}"
                    if "Banned cross-layer root package" in item.message:
                        if key in seen_banned_dirs:
                            continue
                        seen_banned_dirs.add(key)
                    violations.append(item)
            if top in {"src", "agent", "scripts"}:
                violations.extend(_check_ag03_confinement(rel, imports))
            violations.extend(_check_ag04_hygiene(rel, text, tree, pkg, reg_keys))
    return violations


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Run MaaSilverPalace AG-01..AG-05 architecture gate.")
    parser.add_argument("--root", type=Path, default=ROOT)
    parser.add_argument("--json", action="store_true", dest="as_json")
    args = parser.parse_args(argv)
    violations = run_archgate(args.root.resolve())
    if args.as_json:
        payload = {
            "ok": not violations,
            "count": len(violations),
            "violations": [
                {"rule": v.rule, "path": v.path, "line": v.line, "message": v.message} for v in violations
            ],
        }
        print(json.dumps(payload, indent=2, ensure_ascii=False))
    elif violations:
        for v in violations:
            print(v.format(), file=sys.stderr)
        print(f"archgate FAILED: {len(violations)} violation(s).", file=sys.stderr)
    else:
        print("archgate PASSED: 0 violations (AG-01..AG-05).")
    return 1 if violations else 0


if __name__ == "__main__":
    raise SystemExit(main())
