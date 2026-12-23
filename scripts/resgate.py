"""Resource & data governance gate for MaaSilverPalace (RG-01..RG-04).

Rules:
  RG-01  Ban legacy `resource/` & `src/`; cap pipeline JSONs at <= 350 LOC & <= 20 nodes;
         cap `data/**/*.json` at <= 600 LOC.
  RG-02  Grouped pipeline subdirectories & node ID prefix ownership.
  RG-03  Thin locale overlay purity (keys in {recognition, focus, $comment},
         preserve base roi) & `assets/interface.json` pure-Go PI v2.13 profile completeness.
  RG-04  No duplicate node IDs per layer, zero dangling next/on_error/anchor
         refs, and every recognition template exists in base or locale image/.
"""

from __future__ import annotations

import argparse
import json
import sys
from dataclasses import dataclass
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
MAX_PIPELINE_LOC = 350
MAX_PIPELINE_NODES = 20
MAX_DATA_LOC = 600
OVERLAY_ALLOWED_KEYS: frozenset[str] = frozenset({"recognition", "focus", "$comment"})
ALLOWED_CONTROLLER_TYPES: frozenset[str] = frozenset({"Win32", "Linux", "MacOS", "Adb", "PlayCover"})

ALLOWED_PIPE_PREFIXES: tuple[str, ...] = (
    "lifecycle/",
    "navigation/",
    "domains/dailies/",
    "domains/combat/",
    "domains/bounties/",
    "domains/hilbert/",
    "domains/newspaper/",
    "domains/gifting/",
    "domains/milestones/",
    "domains/tradeport/",
    "domains/minigames/coffeehouse/",
    "domains/minigames/scarlet_gambit/",
)

NODE_PREFIX_RULES: tuple[tuple[str, tuple[str, ...]], ...] = (
    ("lifecycle/launch", ("SP_LaunchGame", "SP_Launch_")),
    ("lifecycle/boot", ("SP_StartGame", "SP_Boot_", "SP_InMainWorld_", "SP_InEscMenu_", "SP_NoOp")),
    ("lifecycle/close", ("SP_CloseGame",)),
    (
        "navigation/",
        (
            "SP_EnsureMainWorld",
            "SP_MainWorld_",
            "SP_ReturnWorld_",
            "SP_Overlay_",
            "SP_PressEsc_",
            "SP_OpenEscMenu",
            "SP_EscMenu_",
            "SP_Ariadne",
            "SP_Goto_",
            "SP_Exit_",
            "SP_SG_",
            "SP_Coffee_",
        ),
    ),
    ("domains/dailies/mail", ("SP_ClaimMail", "SP_Mail_")),
    ("domains/dailies/estate", ("SP_ClaimEstate", "SP_Estate_")),
    ("domains/dailies/todo", ("SP_ClaimTodo", "SP_Todo_")),
    ("domains/dailies/pass", ("SP_ClaimPass", "SP_Pass_")),
    ("domains/dailies/events", ("SP_ClaimEvents", "SP_Events_")),
    ("domains/combat/", ("SP_ClaimStamina", "SP_Stamina_")),
    ("domains/bounties/", ("SP_RunBounties", "SP_Bounty_")),
    ("domains/hilbert/", ("SP_RunHilbert", "SP_Hilbert_")),
    ("domains/newspaper/", ("SP_PublishNewspaper", "SP_Newspaper_")),
    ("domains/gifting/", ("SP_GiftAccomplices", "SP_Gifting_")),
    ("domains/milestones/", ("SP_ClaimMilestones", "SP_Milestones_")),
    ("domains/tradeport/", ("SP_TradePortBuy", "SP_TradePort_")),
    ("domains/minigames/coffeehouse/", ("SP_Run_Coffeehouse", "SP_RunCoffee_", "SP_Coffee_")),
    ("domains/minigames/scarlet_gambit/", ("SP_Run_ScarletGambit", "SP_RunSG_", "SG_")),
)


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


def _line_count(path: Path) -> int:
    return len(path.read_text(encoding="utf-8", errors="replace").splitlines())


def _load_json_dict(path: Path, root: Path, out: list[Violation]) -> dict[str, object] | None:
    try:
        doc: object = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        out.append(Violation("RG-01", _rel(root, path), 1, f"Invalid JSON: {exc}"))
        return None
    if not isinstance(doc, dict):
        out.append(Violation("RG-01", _rel(root, path), 1, "JSON root must be an object."))
        return None
    return doc


def _node_prefixes_for(pipe_rel: str) -> tuple[str, ...] | None:
    return next((allowed for prefix, allowed in NODE_PREFIX_RULES if pipe_rel.startswith(prefix)), None)


def _collect_anchors(doc: dict[str, object], anchors: set[str]) -> None:
    for key, val in doc.items():
        if key.startswith("$") or not isinstance(val, dict):
            continue
        raw = val.get("anchor")
        if isinstance(raw, str):
            anchors.add(raw)
        elif isinstance(raw, list):
            anchors.update(item for item in raw if isinstance(item, str))
        elif isinstance(raw, dict):
            anchors.update(ak for ak in raw if isinstance(ak, str))


def _iter_refs(raw: object) -> list[tuple[str, bool]]:
    items = raw if isinstance(raw, list) else ([raw] if raw is not None else [])
    refs: list[tuple[str, bool]] = []
    for item in items:
        if isinstance(item, str):
            name, is_anchor = item, False
        elif isinstance(item, dict) and isinstance(item.get("name"), str):
            name, is_anchor = str(item["name"]), bool(item.get("anchor"))
        else:
            continue
        while name.startswith("[JumpBack]"):
            name = name[len("[JumpBack]") :]
        if name.startswith("[Anchor]"):
            name, is_anchor = name[len("[Anchor]") :], True
        refs.append((name, is_anchor))
    return refs


def _iter_templates(rec: object) -> list[str]:
    if not isinstance(rec, dict) or not isinstance(rec.get("param"), dict):
        return []
    param: dict[str, object] = rec["param"]
    tpl = param.get("template")
    found: list[str] = [tpl] if isinstance(tpl, str) else []
    if isinstance(tpl, list):
        found.extend(t for t in tpl if isinstance(t, str))
    for sub_key in ("all_of", "any_of"):
        sub_items = param.get(sub_key)
        if isinstance(sub_items, list):
            for sub in sub_items:
                found.extend(_iter_templates(sub))
    return found


def _check_rg01(root: Path, asset_res: Path, out: list[Violation]) -> None:
    if (root / "resource").exists():
        out.append(Violation("RG-01", "resource", 1, "Legacy top-level resource/ directory must be removed."))
    if (root / "src").exists():
        out.append(Violation("RG-01", "src", 1, "Legacy Python runtime src/ directory must be removed."))
    if asset_res.is_dir():
        for pf in sorted(asset_res.rglob("pipeline/**/*.json")):
            rel, loc = _rel(root, pf), _line_count(pf)
            if loc > MAX_PIPELINE_LOC:
                out.append(Violation("RG-01", rel, loc, f"Pipeline file {loc} > {MAX_PIPELINE_LOC} LOC cap."))
            doc = _load_json_dict(pf, root, out)
            if doc is not None:
                count = sum(1 for k in doc if not k.startswith("$"))
                if count > MAX_PIPELINE_NODES:
                    out.append(
                        Violation("RG-01", rel, 1, f"Pipeline node count {count} > {MAX_PIPELINE_NODES} cap.")
                    )
    data_dir = root / "data"
    if data_dir.is_dir():
        for df in sorted(data_dir.rglob("*.json")):
            loc = _line_count(df)
            if loc > MAX_DATA_LOC:
                out.append(
                    Violation("RG-01", _rel(root, df), loc, f"Data file {loc} > {MAX_DATA_LOC} LOC cap.")
                )


def _check_rg02(
    root: Path, pipe_root: Path, pipe_rel: str, doc: dict[str, object], out: list[Violation]
) -> None:
    rel = _rel(root, pipe_root / pipe_rel)
    if "/" not in pipe_rel:
        out.append(Violation("RG-02", rel, 1, "Flat pipeline/*.json disallowed; move into a grouped subdir."))
        return
    if not pipe_rel.startswith(ALLOWED_PIPE_PREFIXES):
        out.append(Violation("RG-02", rel, 1, f"Pipeline directory not in allowed groups: '{pipe_rel}'."))
        return
    allowed = _node_prefixes_for(pipe_rel)
    if allowed is None:
        out.append(Violation("RG-02", rel, 1, f"No node prefix ownership rule for '{pipe_rel}'."))
        return
    for nname in doc:
        if not nname.startswith("$") and not nname.startswith(allowed):
            out.append(
                Violation("RG-02", rel, 1, f"Node '{nname}' violates prefix ownership; expected {allowed}.")
            )


def _check_rg03_overlay(
    root: Path,
    locale: str,
    loc_pipe_root: Path,
    base_docs: dict[str, dict[str, object]],
    loc_docs: dict[str, dict[str, object]],
    out: list[Violation],
) -> None:
    for pipe_rel, doc in loc_docs.items():
        rel = _rel(root, loc_pipe_root / pipe_rel)
        if pipe_rel not in base_docs:
            out.append(Violation("RG-03", rel, 1, f"Locale '{locale}' has no matching base '{pipe_rel}'."))
            continue
        base_doc = base_docs[pipe_rel]
        for nname, ndata in doc.items():
            if nname.startswith("$"):
                continue
            if nname not in base_doc:
                out.append(Violation("RG-03", rel, 1, f"Locale '{locale}' node '{nname}' missing in base."))
                continue
            if not isinstance(ndata, dict):
                continue
            extra = sorted(k for k in ndata if k not in OVERLAY_ALLOWED_KEYS)
            if extra:
                msg = f"Locale '{locale}' node '{nname}' has disallowed overlay key(s): {extra}."
                out.append(Violation("RG-03", rel, 1, msg))
            base_node = base_doc[nname]
            base_rec = base_node.get("recognition") if isinstance(base_node, dict) else None
            base_param = base_rec.get("param") if isinstance(base_rec, dict) else None
            ov_rec = ndata.get("recognition")
            if isinstance(base_param, dict) and "roi" in base_param and isinstance(ov_rec, dict):
                ov_param = ov_rec.get("param")
                if not isinstance(ov_param, dict) or "roi" not in ov_param:
                    msg = f"Locale '{locale}' node '{nname}' overrides recognition without preserving 'roi'."
                    out.append(Violation("RG-03", rel, 1, msg))


def _check_rg03_interface(root: Path, asset_res: Path, base_nodes: set[str], out: list[Violation]) -> None:
    iface_path = root / "assets" / "interface.json"
    if not iface_path.is_file() or (doc := _load_json_dict(iface_path, root, out)) is None:
        return
    rel = _rel(root, iface_path)
    raw_text = iface_path.read_text(encoding="utf-8")
    for banned in ("python", ".py", "pretask_launch"):
        if banned in raw_text.lower():
            out.append(Violation("RG-03", rel, 1, f"interface.json contains legacy Python token '{banned}'."))

    agent = doc.get("agent")
    if not isinstance(agent, dict) or agent.get("child_exec") != "{PROJECT_DIR}/../agent/maasp":
        out.append(
            Violation("RG-03", rel, 1, "agent.child_exec must be '{PROJECT_DIR}/../agent/maasp' in repo.")
        )

    if isinstance(controllers := doc.get("controller"), list):
        for ctrl in controllers:
            if isinstance(ctrl, dict) and str(ctrl.get("type", "")) not in ALLOWED_CONTROLLER_TYPES:
                out.append(Violation("RG-03", rel, 1, f"Unsupported controller type: {ctrl.get('type')!r}."))

    prefix = "{PROJECT_DIR}/resource/"
    if isinstance(resources := doc.get("resource"), list):
        for res in resources:
            if not isinstance(res, dict):
                continue
            rname, paths = str(res.get("name", "?")), res.get("path")
            if not isinstance(paths, list) or not paths:
                out.append(Violation("RG-03", rel, 1, f"Profile '{rname}' has empty path list."))
                continue
            if paths[0] != f"{prefix}base":
                out.append(Violation("RG-03", rel, 1, f"Profile '{rname}' must start with '{prefix}base'."))
            for raw_p in paths:
                if not isinstance(raw_p, str):
                    continue
                if ".." in raw_p.split("/"):
                    out.append(Violation("RG-03", rel, 1, f"Profile '{rname}' parent escape: '{raw_p}'."))
                elif not raw_p.startswith(prefix):
                    out.append(Violation("RG-03", rel, 1, f"Profile '{rname}' bad prefix: '{raw_p}'."))
                elif not (asset_res / raw_p[len(prefix) :]).is_dir():
                    out.append(Violation("RG-03", rel, 1, f"Profile '{rname}' dir missing: '{raw_p}'."))
    if isinstance(tasks := doc.get("task"), list):
        for task in tasks:
            if (
                isinstance(task, dict)
                and isinstance(entry := task.get("entry"), str)
                and entry not in base_nodes
            ):
                out.append(Violation("RG-03", rel, 1, f"Task entry '{entry}' missing from base nodes."))


def _check_rg04_layer(
    root: Path,
    layer: str,
    pipe_root: Path,
    docs: dict[str, dict[str, object]],
    valid_nodes: set[str],
    valid_anchors: set[str],
    asset_res: Path,
    out: list[Violation],
) -> None:
    seen: dict[str, str] = {}
    for pipe_rel, doc in docs.items():
        rel = _rel(root, pipe_root / pipe_rel)
        for nname, ndata in doc.items():
            if nname.startswith("$"):
                continue
            if nname in seen:
                out.append(Violation("RG-04", rel, 1, f"Duplicate node ID '{nname}' in '{layer}'."))
            else:
                seen[nname] = pipe_rel
            if not isinstance(ndata, dict):
                continue
            for field in ("next", "on_error"):
                for target, is_anchor in _iter_refs(ndata.get(field)):
                    if is_anchor and target not in valid_anchors and target not in valid_nodes:
                        out.append(
                            Violation("RG-04", rel, 1, f"{nname}.{field} -> unknown '[Anchor]{target}'.")
                        )
                    elif not is_anchor and target not in valid_nodes:
                        out.append(
                            Violation("RG-04", rel, 1, f"{nname}.{field} -> dangling node '{target}'.")
                        )
            for tpl in _iter_templates(ndata.get("recognition")):
                if (
                    not (asset_res / "base" / "image" / tpl).is_file()
                    and not (asset_res / layer / "image" / tpl).is_file()
                ):
                    out.append(Violation("RG-04", rel, 1, f"{nname}.recognition template missing: '{tpl}'."))


def _load_layer_docs(pipe_root: Path, root: Path, out: list[Violation]) -> dict[str, dict[str, object]]:
    if not pipe_root.is_dir():
        return {}
    docs: dict[str, dict[str, object]] = {}
    for pf in sorted(pipe_root.rglob("*.json")):
        if (doc := _load_json_dict(pf, root, out)) is not None:
            docs[pf.relative_to(pipe_root).as_posix()] = doc
    return docs


def run_resgate(root: Path = ROOT) -> list[Violation]:
    out: list[Violation] = []
    asset_res = root / "assets" / "resource"
    _check_rg01(root, asset_res, out)
    if not asset_res.is_dir():
        return out

    base_pipe_root = asset_res / "base" / "pipeline"
    base_docs = _load_layer_docs(base_pipe_root, root, out)
    base_nodes: set[str] = set()
    base_anchors: set[str] = set()
    for pipe_rel, doc in base_docs.items():
        _check_rg02(root, base_pipe_root, pipe_rel, doc, out)
        base_nodes.update(k for k in doc if not k.startswith("$"))
        _collect_anchors(doc, base_anchors)
    _check_rg04_layer(root, "base", base_pipe_root, base_docs, base_nodes, base_anchors, asset_res, out)
    _check_rg03_interface(root, asset_res, base_nodes, out)

    for child in sorted(asset_res.iterdir()):
        if not child.is_dir() or child.name == "base":
            continue
        loc_pipe_root = child / "pipeline"
        loc_docs = _load_layer_docs(loc_pipe_root, root, out)
        for pipe_rel, doc in loc_docs.items():
            _check_rg02(root, loc_pipe_root, pipe_rel, doc, out)
        _check_rg03_overlay(root, child.name, loc_pipe_root, base_docs, loc_docs, out)
        loc_anchors = set(base_anchors)
        for doc in loc_docs.values():
            _collect_anchors(doc, loc_anchors)
        _check_rg04_layer(root, child.name, loc_pipe_root, loc_docs, base_nodes, loc_anchors, asset_res, out)
    return out


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Run MaaSilverPalace RG-01..RG-04 resource gate.")
    parser.add_argument("--root", type=Path, default=ROOT)
    parser.add_argument("--json", action="store_true", dest="as_json")
    args = parser.parse_args(argv)
    violations = run_resgate(args.root.resolve())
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
        print(f"resgate FAILED: {len(violations)} violation(s).", file=sys.stderr)
    else:
        print("resgate PASSED: 0 violations (RG-01..RG-04).")
    return 1 if violations else 0


if __name__ == "__main__":
    raise SystemExit(main())
