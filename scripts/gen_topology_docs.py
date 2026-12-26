"""从 internal/ariadne/topology/*.json 自动生成模块化游戏交互拓扑文档（支持 --check 模式）。"""

from __future__ import annotations

import argparse
import json
import re
import sys
from dataclasses import dataclass
from pathlib import Path
from typing import cast

ROOT = Path(__file__).resolve().parents[1]
TOPOLOGY_SRC_REL = Path("internal") / "ariadne" / "topology"
TOPOLOGY_DOC_REL = Path("docs") / "game" / "topology"

CHROME_LABELS: dict[str, str] = {
    "class_a_full": "A 类完整顶栏（ESC 回父页 + 主页直返大世界）",
    "class_b_esc_trap": "B 类 ESC 陷阱（关闭 X 回父页 + 主页直返大世界）",
    "class_c_no_home": "C 类无主页键（右上 X 关闭回父页）",
    "class_d_back_arrow": "D 类返回箭头（右上返回箭回父页）",
}


@dataclass(frozen=True, slots=True)
class TopologyModule:
    filename: str
    module: str
    title: str
    nodes: list[dict[str, object]]
    edges: list[dict[str, object]]


def _as_str(val: object, default: str = "") -> str:
    return val if isinstance(val, str) else default


def _as_list_str(val: object) -> list[str]:
    if not isinstance(val, list):
        return []
    return [x for x in val if isinstance(x, str)]


def _as_dict(val: object) -> dict[str, object]:
    return cast("dict[str, object]", val) if isinstance(val, dict) else {}


def _base_uri(uri: str) -> str:
    idx = uri.find("@")
    return uri[:idx] if idx >= 0 else uri


def _node_id(uri: str) -> str:
    clean = re.sub(r"[^a-zA-Z0-9_]", "_", uri)
    return f"n_{clean}"


def _esc_label(text: str) -> str:
    return text.replace('"', "'").replace("|", "/").replace("<", "").replace(">", "")


def _fmt_roi(raw: object) -> str:
    if isinstance(raw, list) and len(raw) == 4 and all(isinstance(v, int) for v in raw):
        return f"`[{raw[0]}, {raw[1]}, {raw[2]}, {raw[3]}]`"
    return "—"


def _fmt_keywords(raw: object) -> str:
    kw = _as_dict(raw)
    zh = _as_list_str(kw.get("zh_cn"))
    en = _as_list_str(kw.get("en_us"))
    parts: list[str] = []
    if zh:
        parts.append("ZH: " + " / ".join(zh))
    if en:
        parts.append("EN: " + " / ".join(en))
    return _esc_label(" ; ".join(parts)) if parts else "—"


def _edge_label(edge: dict[str, object]) -> str:
    kind = _as_str(edge.get("trigger_kind"))
    param = _as_dict(edge.get("trigger_param"))
    if kind == "key":
        return f"Key {_as_str(param.get('key'), '?')}"
    if kind == "fast_travel":
        spot = _as_str(param.get("spot"))
        return f"快速移动 ({spot})" if spot else "快速移动"
    if kind == "c3_approach":
        mode = _as_str(param.get("mode"), "approach")
        ikey = _as_str(param.get("interact_key"), "F")
        return f"3C 趋近 ({mode}) + {ikey}"
    if kind == "click":
        xy = param.get("xy")
        xy_txt = (
            f"({xy[0]},{xy[1]})"
            if isinstance(xy, list) and len(xy) == 2 and all(isinstance(v, int) for v in xy)
            else ""
        )
        ck = _as_dict(param.get("click_keywords"))
        zh = _as_list_str(ck.get("zh_cn"))
        if zh:
            return f"Click {zh[0]} {xy_txt}".strip()
        return f"Click {xy_txt}".strip()
    return kind or "transition"


def _fmt_edge_param(edge: dict[str, object]) -> str:
    param = _as_dict(edge.get("trigger_param"))
    parts: list[str] = []
    xy = param.get("xy")
    if isinstance(xy, list) and len(xy) == 2:
        parts.append(f"xy={xy}")
    if key := _as_str(param.get("key")):
        parts.append(f"key={key}")
    if skill := _as_str(param.get("skill")):
        parts.append(f"skill={skill}")
    if mode := _as_str(param.get("mode")):
        parts.append(f"mode={mode}")
    if spot := _as_str(param.get("spot")):
        parts.append(f"spot={spot}")
    ck = _as_dict(param.get("click_keywords"))
    if zh := _as_list_str(ck.get("zh_cn")):
        parts.append("OCR=" + "/".join(zh[:2]))
    if settle := param.get("settle_ms"):
        parts.append(f"settle={settle}ms")
    return _esc_label(", ".join(parts)) if parts else "—"


def _load_modules(root: Path) -> list[TopologyModule]:
    topo_dir = root / TOPOLOGY_SRC_REL
    if not topo_dir.is_dir():
        raise FileNotFoundError(f"Missing topology directory: {topo_dir}")
    modules: list[TopologyModule] = []
    for path in sorted(topo_dir.glob("*.json")):
        raw = cast("dict[str, object]", json.loads(path.read_text(encoding="utf-8")))
        nodes = [cast("dict[str, object]", n) for n in raw.get("nodes", []) if isinstance(n, dict)]  # type: ignore[union-attr]
        edges = [cast("dict[str, object]", e) for e in raw.get("edges", []) if isinstance(e, dict)]  # type: ignore[union-attr]
        modules.append(
            TopologyModule(
                filename=path.name,
                module=_as_str(raw.get("module"), path.stem),
                title=_as_str(raw.get("title"), path.stem),
                nodes=nodes,
                edges=edges,
            )
        )
    return modules


def _synthesize_return_edges(
    mod: TopologyModule, explicit_pairs: set[tuple[str, str]]
) -> list[tuple[str, str, str]]:
    """镜像 internal/ariadne/router.go 中 synthesizeChromeEdges 的隐式返回边。"""
    synthesized: list[tuple[str, str, str]] = []
    for node in mod.nodes:
        uri = _as_str(node.get("uri"))
        kind = _as_str(node.get("kind"))
        chrome = _as_str(node.get("chrome_class"))
        parent = _as_str(node.get("parent_uri"))
        if uri == "sp://boot/bilibili_login":
            if (uri, "sp://boot/login") not in explicit_pairs:
                synthesized.append((uri, "sp://boot/login", "等待登录完成"))
            continue
        if uri in {"sp://menu/root/p1", "sp://menu/root/p2"} or kind != "stack_view":
            continue
        if chrome == "class_b_esc_trap":
            if parent and (uri, parent) not in explicit_pairs:
                synthesized.append((uri, parent, "合成: 右上 X (1230,42)"))
            if (uri, "sp://world/idle") not in explicit_pairs:
                synthesized.append((uri, "sp://world/idle", "合成: 主页 (1179,42)"))
        elif chrome in {"class_c_no_home", "class_d_back_arrow"}:
            if parent and (uri, parent) not in explicit_pairs:
                synthesized.append((uri, parent, "合成: 右上关闭/返回 (1230,42)"))
        else:
            if parent and (uri, parent) not in explicit_pairs:
                synthesized.append((uri, parent, "合成: ESC 弹栈"))
            if (uri, "sp://world/idle") not in explicit_pairs:
                synthesized.append((uri, "sp://world/idle", "合成: 主页 (1179,42)"))
    return synthesized


def _render_module_doc(mod: TopologyModule, uri_to_module: dict[str, str]) -> str:
    local_uris = {_as_str(n.get("uri")) for n in mod.nodes}
    explicit_pairs = {(_as_str(e.get("from_uri")), _as_str(e.get("to_uri"))) for e in mod.edges}
    synth_edges = _synthesize_return_edges(mod, explicit_pairs)

    external_uris: list[str] = []
    seen_ext: set[str] = set()

    def _note_uri(u: str) -> None:
        if u and u not in local_uris and u not in seen_ext:
            seen_ext.add(u)
            external_uris.append(u)

    for e in mod.edges:
        _note_uri(_as_str(e.get("from_uri")))
        _note_uri(_as_str(e.get("to_uri")))
    for src, dst, _ in synth_edges:
        _note_uri(src)
        _note_uri(dst)

    lines: list[str] = [
        f"# Ariadne 子拓扑：{mod.module}",
        "",
        f"> 由 `scripts/gen_topology_docs.py` 从 `internal/ariadne/topology/{mod.filename}` 确定性生成，禁止手改。",
        "",
        f"**模块范围**：{mod.title}",
        "",
        f"- 本模块节点数：`{len(mod.nodes)}`",
        f"- 显式跳转边：`{len(mod.edges)}` 条；路由器隐式合成返回边：`{len(synth_edges)}` 条",
        "- 返回总览：[docs/game/topology/README.md](README.md)",
        "",
        "## 1. 交互状态流转图",
        "",
        "实线 `-->` 表示模块 JSON 中声明的显式跳转边；虚线 `-.->` 表示 `Ariadne` 根据 `chrome_class` 自动合成的返回/主页边；圆角矩形表示跨模块锚点。",
        "",
        "```mermaid",
        "flowchart TD",
    ]

    for node in mod.nodes:
        uri = _as_str(node.get("uri"))
        kind = _as_str(node.get("kind"))
        label = _esc_label(f"{uri}\\n[{kind}]")
        lines.append(f'    {_node_id(uri)}["{label}"]')
    for ext in external_uris:
        owner = uri_to_module.get(_base_uri(ext), "external")
        label = _esc_label(f"{ext}\\n(来自 {owner})")
        lines.append(f'    {_node_id(ext)}(["{label}"])')

    for edge in mod.edges:
        src = _as_str(edge.get("from_uri"))
        dst = _as_str(edge.get("to_uri"))
        lbl = _esc_label(_edge_label(edge))
        lines.append(f'    {_node_id(src)} -->|"{lbl}"| {_node_id(dst)}')
    for src, dst, lbl in synth_edges:
        lines.append(f'    {_node_id(src)} -.->|"{_esc_label(lbl)}"| {_node_id(dst)}')

    lines.extend(
        [
            "```",
            "",
            "## 2. 节点契约表（1280×720）",
            "",
            "| StateURI | Kind | ChromeClass | ParentURI | 主 ROI | 识别关键词 |",
            "| :--- | :--- | :--- | :--- | :--- | :--- |",
        ]
    )
    for node in mod.nodes:
        uri = _as_str(node.get("uri"))
        kind = _as_str(node.get("kind"))
        chrome = _as_str(node.get("chrome_class"), "—")
        parent = _as_str(node.get("parent_uri"), "—")
        roi = _fmt_roi(node.get("roi"))
        kws = _fmt_keywords(node.get("keywords"))
        parent_cell = f"`{parent}`" if parent != "—" else "—"
        chrome_cell = f"`{chrome}`" if chrome != "—" else "—"
        lines.append(f"| `{uri}` | `{kind}` | {chrome_cell} | {parent_cell} | {roi} | {kws} |")

    lines.extend(
        [
            "",
            "## 3. 显式跳转边表",
            "",
        ]
    )
    if not mod.edges:
        lines.append("本模块仅通过节点 `chrome_class` 与 `parent_uri` 自动合成返回边，无额外显式跳转边。")
    else:
        lines.extend(
            [
                "| From | To | Trigger | 参数 | Expected URIs | 栈/点位语义 |",
                "| :--- | :--- | :--- | :--- | :--- | :--- |",
            ]
        )
        for edge in mod.edges:
            src = _as_str(edge.get("from_uri"))
            dst = _as_str(edge.get("to_uri"))
            trig = _as_str(edge.get("trigger_kind"))
            param = _fmt_edge_param(edge)
            exp = ", ".join(f"`{u}`" for u in _as_list_str(edge.get("expected_uris"))) or "—"
            sem_parts: list[str] = []
            if edge.get("pushes_history"):
                sem_parts.append("push")
            if edge.get("replaces_stack_to_world"):
                sem_parts.append("reset->world")
            if spot := _as_str(edge.get("grants_spot")):
                sem_parts.append(f"spot={spot}")
            sem = ", ".join(sem_parts) if sem_parts else "—"
            lines.append(f"| `{src}` | `{dst}` | `{trig}` | {param} | {exp} | {sem} |")

    lines.append("")
    return "\n".join(lines)


def _render_index(modules: list[TopologyModule]) -> str:
    total_nodes = sum(len(m.nodes) for m in modules)
    total_edges = sum(len(m.edges) for m in modules)
    lines: list[str] = [
        "# 《白银之城》模块化 UI 交互状态拓扑（Ariadne 真相源）",
        "",
        "> 由 `scripts/gen_topology_docs.py` 从 `internal/ariadne/topology/*.json` 确定性生成，并纳入 `scripts/verify_repo.py --fast`（`contracts/topology-docs`）零漂移门禁。",
        "",
        f"全游戏界面拓扑不再堆叠在单张巨图内，而是按业务域拆分为 **{len(modules)} 个独立 JSON 模块**（共 `{total_nodes}` 个实机状态节点、`{total_edges}` 条显式跳转边，外加由 `chrome_class` 自动合成的返回与一键主页边），编译期经 `//go:embed topology/*.json` 合并为 Ariadne 运行时图谱，并自动生成下方模块化 Mermaid 文档。",
        "",
        "## 1. 模块索引（按分类器匹配优先级排序）",
        "",
        "> 注意：文件前缀数字决定分类器在同优先级桶内的匹配顺序（例如 `20_hilbert.json` 必须早于 `30_combat.json`，保证旅馆暂停菜单「保留进度」优先于通用战斗暂停「退出战斗」命中）。",
        "",
        "| 顺序 | 模块 | 源码分片 | 节点数 | 显式边数 | 范围说明 | 子拓扑图 |",
        "| :---: | :--- | :--- | ---: | ---: | :--- | :--- |",
    ]
    for idx, mod in enumerate(modules, start=1):
        lines.append(
            f"| `{idx:02d}` | `{mod.module}` | `internal/ariadne/topology/{mod.filename}` | "
            f"{len(mod.nodes)} | {len(mod.edges)} | {mod.title} | [{mod.module}.md]({mod.module}.md) |"
        )

    lines.extend(
        [
            "",
            "## 2. 跨模块枢纽总览",
            "",
            "各业务子拓扑仅通过标准锚点（`sp://world/idle`、`sp://menu/root/p1`、`sp://menu/root/p2`、`sp://menu/todo`、`sp://menu/universal_affairs`）挂载，互不横向耦合。",
            "",
            "```mermaid",
            "flowchart LR",
            '    Core["00_core\\n启动 / 浮层 / 大世界 / ESC / 地图"]',
            '    Dailies["10_dailies\\n日常 2D 菜单 (14 节点)"]',
            '    Hilbert["20_hilbert\\n希尔伯特旅馆 (6 节点)"]',
            '    Combat["30_combat\\n历练与实时战斗 (7 节点)"]',
            '    Bounties["40_bounties\\n悬赏缉录与公契墙 (3 节点)"]',
            '    Coffee["50_coffeehouse\\n咖啡工坊 (3 节点)"]',
            '    SG["60_scarlet_gambit\\n红藤秘弈 (2 节点)"]',
            '    Core -->|"ESC P1 / P2"| Dailies',
            '    Core -->|"ESC P2 / 大世界公契栏"| Bounties',
            '    Dailies -->|"待办 -> 历练"| Combat',
            '    Dailies -->|"待办 -> 希尔伯特"| Hilbert',
            '    Dailies -->|"万能事务 -> 快速移动"| Coffee',
            '    Dailies -->|"万能事务 -> 快速移动"| SG',
            '    Hilbert -.->|"保留进度 / 住宿中止退出"| Core',
            '    Combat -.->|"退出历练 / 放弃奖励 / 暂停退出"| Core',
            '    Bounties -.->|"公契墙关闭 / 缉录关闭"| Core',
            '    Coffee -.->|"营业完成退出 / 结束经营确认"| Core',
            '    SG -.->|"关卡选择返回 / 大厅关闭 X"| Core',
            "```",
            "",
            "## 3. 通用 Chrome 返回语义（路由器自动合成）",
            "",
            "`internal/ariadne/router.go` 会为所有 `kind = stack_view` 节点按 `chrome_class` 自动合成标准返回边（若模块内已声明同名显式边则不重复生成）：",
            "",
            "| ChromeClass | 自动合成边规则 |",
            "| :--- | :--- |",
        ]
    )
    for key, desc in CHROME_LABELS.items():
        lines.append(f"| `{key}` | {desc} |")

    lines.extend(
        [
            "",
            "## 4. 新增界面或扩展子拓扑步骤",
            "",
            "1. 在 `internal/ariadne/topology/<xx>_<domain>.json` 中补充实机截图验证过的 `node`（含 1280×720 `roi` 与多语系 `keywords`）和 `edge`。",
            "2. 在 `internal/ariadne/uri.go` 登记常量，并在 `internal/ariadne/ariadne_test.go` 补一条从新界面回到 `sp://world/idle` 的 Dijkstra 路由断言。",
            "3. 运行 `uv run python scripts/gen_topology_docs.py` 刷新本文档目录，并执行 `uv run python scripts/verify_repo.py --fast` 校验零漂移。",
            "",
        ]
    )
    return "\n".join(lines)


def render_all(root: Path = ROOT) -> dict[Path, str]:
    modules = _load_modules(root)
    uri_to_module: dict[str, str] = {}
    for mod in modules:
        for node in mod.nodes:
            uri = _as_str(node.get("uri"))
            if uri:
                uri_to_module[uri] = mod.module

    out_dir = root / TOPOLOGY_DOC_REL
    rendered: dict[Path, str] = {out_dir / "README.md": _render_index(modules)}
    for mod in modules:
        rendered[out_dir / f"{mod.module}.md"] = _render_module_doc(mod, uri_to_module)
    return rendered


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Generate or check modular Ariadne topology docs.")
    parser.add_argument("--root", type=Path, default=ROOT)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args(argv)
    root = args.root.resolve()
    out_dir = root / TOPOLOGY_DOC_REL
    expected = render_all(root)

    if args.check:
        drifts: list[str] = []
        if not out_dir.is_dir():
            drifts.append(f"Missing directory: {out_dir}")
        else:
            existing_md = {p.resolve() for p in out_dir.glob("*.md")}
            expected_paths = {p.resolve() for p in expected}
            for stale in sorted(existing_md - expected_paths):
                drifts.append(f"Stale topology doc: {stale.relative_to(root).as_posix()}")
            for path, content in sorted(expected.items()):
                if not path.is_file() or path.read_text(encoding="utf-8") != content:
                    drifts.append(f"Drift: {path.relative_to(root).as_posix()}")
        if drifts:
            print(
                "Topology docs drift detected. Run `uv run python scripts/gen_topology_docs.py`:\n"
                + "\n".join(f"  - {d}" for d in drifts),
                file=sys.stderr,
            )
            return 1
        return 0

    out_dir.mkdir(parents=True, exist_ok=True)
    expected_paths = {p.resolve() for p in expected}
    for stale in out_dir.glob("*.md"):
        if stale.resolve() not in expected_paths:
            stale.unlink()
    for path, content in sorted(expected.items()):
        path.write_text(content, encoding="utf-8", newline="\n")
    print(f"Wrote {len(expected)} modular topology docs under {out_dir}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
