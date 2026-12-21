"""Unit tests for scripts/resgate.py (RG-01..RG-04) and resource governance helpers."""

from __future__ import annotations

import importlib.util
import json
import sys
from pathlib import Path
from typing import Any

import pytest


def _imp(name: str) -> Any:
    path = Path(__file__).resolve().parents[1] / "scripts" / f"{name}.py"
    spec = importlib.util.spec_from_file_location(name, path)
    assert spec is not None and spec.loader is not None
    mod = importlib.util.module_from_spec(spec)
    sys.modules[name] = mod
    spec.loader.exec_module(mod)
    return mod


resgate, verify_repo = _imp("resgate"), _imp("verify_repo")


def _wj(p: Path, d: Any) -> None:
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(json.dumps(d, ensure_ascii=False) + "\n", encoding="utf-8")


def _repo(r: Path) -> Path:
    img = r / "assets/resource/base/image/stamina/lock.png"
    img.parent.mkdir(parents=True, exist_ok=True)
    img.write_bytes(b"png")
    bp = r / "assets/resource/base/pipeline"
    _wj(
        bp / "lifecycle/boot.json",
        {
            "$comment": "b",
            "SP_StartGame": {
                "recognition": {"type": "OCR", "param": {"roi": [0, 0, 100, 100]}},
                "next": ["SP_EnsureMainWorld"],
                "anchor": {"BOOT_OK": "SP_StartGame"},
            },
        },
    )
    _wj(
        bp / "navigation/world.json",
        {
            "SP_EnsureMainWorld": {
                "recognition": {
                    "type": "TemplateMatch",
                    "param": {"template": "stamina/lock.png", "roi": [10, 10, 50, 50]},
                },
                "next": ["[JumpBack][Anchor]BOOT_OK"],
            }
        },
    )
    _wj(
        bp / "domains/dailies/mail.json",
        {
            "SP_ClaimMail": {"recognition": {"type": "DirectHit", "param": {}}, "next": ["SP_Mail_Done"]},
            "SP_Mail_Done": {"recognition": {"type": "DirectHit", "param": {}}},
        },
    )
    _wj(
        r / "assets/resource/zh_cn/pipeline/lifecycle/boot.json",
        {
            "SP_StartGame": {
                "$comment": "zh",
                "recognition": {"type": "OCR", "param": {"expected": ["开始游戏"], "roi": [0, 0, 100, 100]}},
            }
        },
    )
    _wj(
        r / "assets/resource/en_us/pipeline/lifecycle/boot.json",
        {
            "SP_StartGame": {
                "focus": {"Node.Recognition.Succeeded": "Start"},
                "recognition": {
                    "type": "OCR",
                    "param": {"expected": ["Start Game"], "roi": [0, 0, 100, 100]},
                },
            }
        },
    )
    _wj(
        r / "assets/interface.json",
        {
            "resource": [
                {"name": "CN", "path": ["{PROJECT_DIR}/resource/base", "{PROJECT_DIR}/resource/zh_cn"]},
                {
                    "name": "Global-EN",
                    "path": ["{PROJECT_DIR}/resource/base", "{PROJECT_DIR}/resource/en_us"],
                },
            ],
            "task": [
                {"name": "StartGame", "entry": "SP_StartGame"},
                {"name": "ClaimMail", "entry": "SP_ClaimMail"},
            ],
        },
    )
    _wj(
        r / "data/combat/meta_and_categories.json",
        {"schema_version": 1, "coordinate_space": {}, "ui_layout": {}, "categories": []},
    )
    _wj(r / "data/combat/stages/daily.json", {"stages": [{"id": "s1"}]})
    return r


def _has(vs: list[Any], rule: str, s: str) -> bool:
    return any(v.rule == rule and s in v.message for v in vs)


@pytest.mark.unit
def test_valid_multilocale_tree_passes(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    repo = _repo(tmp_path)
    assert resgate.run_resgate(repo) == [] and resgate.main(["--root", str(repo), "--json"]) == 0
    assert json.loads(capsys.readouterr().out) == {"ok": True, "count": 0, "violations": []}


@pytest.mark.unit
def test_rg01_through_rg04_violations(tmp_path: Path) -> None:
    r1 = _repo(tmp_path / "rg01")
    (r1 / "resource").mkdir()
    _wj(
        r1 / "assets/resource/base/pipeline/domains/dailies/mail_big.json",
        {f"SP_Mail_{i}": {"recognition": {"type": "DirectHit"}} for i in range(21)},
    )
    arena = r1 / "assets/resource/base/pipeline/domains/combat/arena.json"
    arena.parent.mkdir(parents=True, exist_ok=True)
    arena.write_text(
        '{\n  "SP_Stamina_0": {"recognition": {"type": "DirectHit"}}\n' + " \n" * 352 + "}\n", "utf-8"
    )
    huge = r1 / "data/scarlet_gambit/huge.json"
    huge.parent.mkdir(parents=True, exist_ok=True)
    huge.write_text("{\n" + "\n".join(f'  "k{i}": {i},' for i in range(605)) + '\n  "end": 0\n}\n', "utf-8")
    v1 = resgate.run_resgate(r1)
    assert all(
        _has(v1, "RG-01", n) for n in ("resource/", "node count 21 > 20", "> 350 LOC cap", "> 600 LOC cap")
    )

    r2 = _repo(tmp_path / "rg02")
    _wj(r2 / "assets/resource/base/pipeline/common.json", {"SP_NoOp": {"recognition": {"type": "DirectHit"}}})
    _wj(
        r2 / "assets/resource/base/pipeline/domains/dailies/mail_bad.json",
        {"SP_Estate_Wrong": {"recognition": {"type": "DirectHit"}}},
    )
    v2 = resgate.run_resgate(r2)
    assert _has(v2, "RG-02", "Flat pipeline/*.json") and _has(v2, "RG-02", "prefix ownership")

    r3 = _repo(tmp_path / "rg03")
    _wj(
        r3 / "assets/resource/zh_cn/pipeline/lifecycle/boot.json",
        {
            "SP_StartGame": {
                "next": ["SP_EnsureMainWorld"],
                "action": {"type": "Click"},
                "recognition": {"type": "OCR", "param": {"expected": ["开始"]}},
            }
        },
    )
    _wj(
        r3 / "assets/interface.json",
        {
            "resource": [
                {"name": "CN", "path": ["{PROJECT_DIR}/../resource", "{PROJECT_DIR}/resource/base"]}
            ],
            "task": [{"name": "Ghost", "entry": "SP_MissingEntry"}],
        },
    )
    v3 = resgate.run_resgate(r3)
    assert all(
        _has(v3, "RG-03", n)
        for n in ("disallowed overlay key", "preserving 'roi'", "parent escape", "SP_MissingEntry")
    )

    r4 = _repo(tmp_path / "rg04")
    _wj(
        r4 / "assets/resource/base/pipeline/domains/dailies/mail_dup.json",
        {
            "SP_ClaimMail": {
                "recognition": {
                    "type": "And",
                    "param": {
                        "all_of": [{"type": "TemplateMatch", "param": {"template": ["missing/icon.png"]}}]
                    },
                },
                "next": ["SP_Mail_NonExistent"],
            }
        },
    )
    v4 = resgate.run_resgate(r4)
    assert all(_has(v4, "RG-04", n) for n in ("Duplicate node ID", "dangling node", "missing/icon.png"))


@pytest.mark.unit
def test_verify_repo_shard_reassembly_helpers(tmp_path: Path) -> None:
    repo = _repo(tmp_path)
    combat = verify_repo._reassemble_combat_stages(repo / "data/combat")
    assert combat is not None and combat["stages"] == [{"id": "s1"}]
    ui = repo / "data/scarlet_gambit/ui_layout"
    _wj(ui / "states_and_anchors.json", {"schema_version": 1, "states": {}})
    _wj(ui / "geometry_and_slots.json", {"shop_slots": [1, 2]})
    assert verify_repo._reassemble_dict_shards(ui) == {
        "schema_version": 1,
        "states": {},
        "shop_slots": [1, 2],
    }
    inf = repo / "data/scarlet_gambit/informants"
    _wj(inf / "part_a.json", {"schema_version": 1, "informants": [{"id": "a"}]})
    _wj(inf / "part_b.json", {"schema_version": 1, "informants": [{"id": "b"}]})
    assert verify_repo._reassemble_informants(inf) == {
        "schema_version": 1,
        "informants": [{"id": "a"}, {"id": "b"}],
    }


def test_live_repository_passes_resgate_and_maafw_bundles() -> None:
    from maa.resource import Resource

    from maasp.catalog import BUILTIN_TASKS
    from maasp.platform import (
        DEFAULT_EN_US_OVERLAY,
        DEFAULT_RESOURCE_DIR,
        DEFAULT_ZH_CN_OVERLAY,
        PROJECT_ROOT,
        RuntimeConfig,
        init_maa_options,
    )

    assert resgate.run_resgate(PROJECT_ROOT) == []
    init_maa_options(RuntimeConfig(inference_provider="cpu"))
    cn, en = Resource(), Resource()
    cn.use_cpu()
    en.use_cpu()
    assert (
        cn.post_bundle(DEFAULT_RESOURCE_DIR).wait().succeeded
        and cn.post_bundle(DEFAULT_ZH_CN_OVERLAY).wait().succeeded
    )
    assert (
        en.post_bundle(DEFAULT_RESOURCE_DIR).wait().succeeded
        and en.post_bundle(DEFAULT_EN_US_OVERLAY).wait().succeeded
    )
    nodes = set(cn.node_list)
    assert nodes == set(en.node_list) and len(nodes) >= 204
    assert all(t.entry in nodes for t in BUILTIN_TASKS)
    assert {"SP_Ariadne_EnsureWorld", "SP_Ariadne_GotoSG", "SP_Ariadne_GotoCoffee"}.issubset(nodes)
