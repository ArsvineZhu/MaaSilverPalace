"""Diff an auto-discovery JSONL log of unknown shop items against data/scarlet_gambit/ catalogs.

Reads runtime-emitted unknown item sightings (one JSON object per line), filters out
items already present in ``data/scarlet_gambit/{informants/*.json,drinks.json,wax_seals.json}``
(or single-file ``informants.json``), synthesizes schema-validated draft JSON entries, and
prints ready-to-paste snippets for catalog updates.

Usage:
    uv run python scripts/catalog_diff.py logs/unknown_items.jsonl
    uv run python scripts/catalog_diff.py logs/unknown_items.jsonl --format json
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
from pathlib import Path
from typing import Any

from jsonschema import Draft202012Validator

REPO_ROOT = Path(__file__).resolve().parents[1]
SCHEMAS_DIR = REPO_ROOT / "schemas"

_NON_ALNUM_RE = re.compile(r"[^a-z0-9]+")
_NON_WORD_RE = re.compile(r"[^\w]+", re.UNICODE)
_EDITION_CLEAN_RE = re.compile(
    r"(?i)\b(?:fear\s*:\s*\+?\s*50\s*chips?\.?|delight\s*:\s*(?:1\.5\s*[x×]|[x×]\s*1\.5)\s*integrity\.?)"
)

_HAND_PATTERNS: tuple[tuple[str, str], ...] = (
    ("straight flush", "straight_flush"),
    ("four of a kind", "four_of_a_kind"),
    ("full house", "full_house"),
    ("three of a kind", "three_of_a_kind"),
    ("two pair", "two_pair"),
    ("one pair", "one_pair"),
    ("high card", "high_card"),
    ("flush", "flush"),
    ("straight", "straight"),
)

_SUITS: tuple[str, ...] = ("moon", "rose", "snowflake", "feather")
_INSIGNIA_HINTS: tuple[tuple[str, str], ...] = (
    ("seize", "seize"),
    ("bellow", "bellow"),
    ("chaos", "chaos"),
    ("chance", "opportune_chance"),
    ("morph", "morph"),
    ("sacrifice", "sacrifice"),
    ("lurk", "lurk"),
    ("bind", "bind"),
)


def _slugify(name: str, *, locale: str = "en_us") -> str:
    slug = _NON_ALNUM_RE.sub("_", name.strip().lower()).strip("_")
    if slug:
        return slug
    digest = hashlib.blake2b(name.strip().encode("utf-8"), digest_size=3).hexdigest()
    return f"{locale}_{digest}"


def _normalize_key(name: str) -> str:
    return " ".join(_NON_WORD_RE.sub(" ", name.lower()).split())


def _default_data_dir() -> Path:
    for candidate in (
        REPO_ROOT / "data" / "scarlet_gambit",
        REPO_ROOT / "assets" / "resource" / "base" / "data",
        REPO_ROOT / "resource" / "base" / "data",
        REPO_ROOT / "resource" / "data",
    ):
        if candidate.is_dir():
            return candidate
    return REPO_ROOT / "data" / "scarlet_gambit"


def _iter_catalog_docs(data_dir: Path, filename: str) -> list[dict[str, Any]]:
    path = data_dir / filename
    candidates = [path] if path.is_file() else []
    if not candidates:
        shard_dir = data_dir / path.stem
        if shard_dir.is_dir():
            candidates = sorted(shard_dir.glob("*.json"))
    docs: list[dict[str, Any]] = []
    for candidate in candidates:
        try:
            doc = json.loads(candidate.read_text(encoding="utf-8"))
        except OSError, json.JSONDecodeError:
            continue
        if isinstance(doc, dict):
            docs.append(doc)
    return docs


def _load_existing_keys(data_dir: Path, filename: str, list_key: str) -> set[str]:
    keys: set[str] = set()
    for doc in _iter_catalog_docs(data_dir, filename):
        for entry in doc.get(list_key, []):
            if not isinstance(entry, dict):
                continue
            entry_id = entry.get("id")
            if isinstance(entry_id, str) and entry_id.strip():
                keys.add(_normalize_key(entry_id))
            names_obj = entry.get("names")
            if isinstance(names_obj, dict):
                for loc_name in names_obj.values():
                    if isinstance(loc_name, str) and loc_name.strip():
                        keys.add(_normalize_key(loc_name))
            for alias in entry.get("aliases", []):
                if isinstance(alias, str) and alias.strip():
                    keys.add(_normalize_key(alias))
    return keys


def _detect_hand_type(text: str) -> str | None:
    lower = text.lower()
    for pat, ht in _HAND_PATTERNS:
        if pat in lower:
            return ht
    return None


def _draft_informant_effects(description: str) -> list[dict[str, Any]]:
    cleaned = " ".join(_EDITION_CLEAN_RE.sub(" ", description).split())
    lower = cleaned.lower()
    if not cleaned:
        return [{"trigger": "passive", "note": "TODO: verify effect from in-game tooltip"}]

    chips = sum(float(m.group(1)) for m in re.finditer(r"(?i)\+\s*(\d+(?:\.\d+)?)\s*chips?", cleaned))
    integrity = sum(float(m.group(1)) for m in re.finditer(r"(?i)\+\s*(\d+(?:\.\d+)?)\s*integrity", cleaned))
    x_mult = 1.0
    for m in re.finditer(r"(?i)(?:[x×]\s*(\d+(?:\.\d+)?)|(\d+(?:\.\d+)?)\s*[x×])\s*integrity", cleaned):
        val = float(m.group(1) or m.group(2))
        if val > 0:
            x_mult *= val

    effect: dict[str, Any]
    if "non-scoring" in lower or "non scoring" in lower or "unscored" in lower:
        effect = {"trigger": "per_non_scoring_card"}
    elif "remaining discard" in lower or "each discard" in lower:
        effect = {"trigger": "per_remaining_discard"}
    elif "face card" in lower:
        effect = {"trigger": "on_scored_card", "rank_filter": ["face"]}
    elif any(re.search(rf"\b{s}\b", lower) for s in _SUITS):
        suits = [s for s in _SUITS if re.search(rf"\b{s}\b", lower)]
        effect = {"trigger": "on_scored_card", "suit_filter": suits}
    elif chips == 0.0 and integrity == 0.0 and x_mult == 1.0:
        effect = {"trigger": "passive", "note": "TODO: review passive rule"}
        m_hs = re.search(r"hand\s*size\s*:?\s*([+-]?\d+)", lower)
        if m_hs:
            effect["max_hand_size_delta"] = int(m_hs.group(1))
        m_disc = re.search(r"\+\s*(\d+)\s*discards?", lower)
        if m_disc:
            effect["extra_discards"] = int(m_disc.group(1))
        return [effect]
    else:
        effect = {"trigger": "on_hand_played"}

    hand_type = _detect_hand_type(cleaned)
    if hand_type is not None and effect["trigger"] == "on_hand_played":
        mode = "includes" if ("include" in lower or "contain" in lower) else "exact"
        effect["hand_condition"] = {"mode": mode, "hand_types": [hand_type]}

    if "distinct point" in lower or "distinct rank" in lower:
        m_dist = re.search(r"(?:>=|at least)\s*(\d+)", lower)
        effect["min_distinct_ranks"] = int(m_dist.group(1)) if m_dist else 2

    if "permanently" in lower or "permanent" in lower:
        if integrity > 0:
            effect["scaling"] = {"stat": "integrity", "delta": integrity, "scope": "run"}
        elif chips > 0:
            effect["scaling"] = {"stat": "chips", "delta": chips, "scope": "run"}
        elif x_mult > 1.0:
            effect["scaling"] = {"stat": "x_integrity", "delta": x_mult, "scope": "run"}
    else:
        if chips > 0:
            effect["chips"] = chips
        if integrity > 0:
            effect["integrity"] = integrity
        if x_mult != 1.0:
            effect["x_integrity"] = x_mult

    return [effect]


def _detect_locale(raw: dict[str, Any], text: str) -> str:
    explicit = raw.get("locale")
    if isinstance(explicit, str) and re.fullmatch(r"[a-z]{2}_[a-z]{2}", explicit.strip().lower()):
        return explicit.strip().lower()
    if any("\u4e00" <= ch <= "\u9fff" for ch in text):
        return "zh_cn"
    return "en_us"


def _build_informant_entry(raw: dict[str, Any]) -> dict[str, Any]:
    name = str(raw.get("name", "")).strip()
    rarity = str(raw.get("rarity") or "unknown").strip().lower()
    if rarity not in {"common", "rare", "epic", "legendary", "unknown"}:
        rarity = "unknown"
    desc = str(raw.get("description", "")).strip()
    locale = _detect_locale(raw, f"{name} {desc}")
    price = raw.get("price", raw.get("base_cost"))
    base_cost = int(price) if isinstance(price, int) and price >= 0 else None
    entry: dict[str, Any] = {
        "id": _slugify(name, locale=locale),
        "names": {locale: name},
        "rarity": rarity,
        "base_cost": base_cost,
        "verified": False,
        "effects": _draft_informant_effects(desc),
    }
    if desc:
        entry["descriptions"] = {locale: desc}
    return entry


def _build_drink_entry(raw: dict[str, Any]) -> dict[str, Any]:
    name = str(raw.get("name", "")).strip()
    desc = str(raw.get("description", "")).strip()
    locale = _detect_locale(raw, f"{name} {desc}")
    target = _detect_hand_type(f"{name} {desc}") or "high_card"
    m_chips = re.search(r"(?i)\+\s*(\d+)\s*chips?", desc)
    m_int = re.search(r"(?i)\+\s*(\d+)\s*integrity", desc)
    price = raw.get("price", raw.get("base_cost", 3))
    base_cost = int(price) if isinstance(price, int) and price >= 0 else 3
    entry: dict[str, Any] = {
        "id": _slugify(name, locale=locale),
        "names": {locale: name},
        "target_hand_type": target,
        "chips_delta": int(m_chips.group(1)) if m_chips else 0,
        "integrity_delta": int(m_int.group(1)) if m_int else 0,
        "base_cost": base_cost,
        "verified": False,
    }
    if desc:
        entry["descriptions"] = {locale: desc}
    return entry


def _build_wax_seal_entry(raw: dict[str, Any]) -> dict[str, Any]:
    name = str(raw.get("name", "")).strip()
    desc = str(raw.get("description", "")).strip()
    locale = _detect_locale(raw, f"{name} {desc}")
    lower = f"{name} {desc}".lower()
    price = raw.get("price", raw.get("base_cost"))
    base_cost = int(price) if isinstance(price, int) and price >= 0 else None

    entry: dict[str, Any] = {
        "id": _slugify(name, locale=locale),
        "names": {locale: name},
        "base_cost": base_cost,
        "effect_kind": "utility",
        "verified": False,
    }
    if desc:
        entry["descriptions"] = {locale: desc}

    for hint, ins_id in _INSIGNIA_HINTS:
        if hint in lower:
            entry["effect_kind"] = "apply_insignia"
            entry["applies_insignia"] = ins_id
            break
    else:
        if "fear" in lower:
            entry["effect_kind"] = "apply_edition"
            entry["applies_edition"] = "fear"
        elif "delight" in lower:
            entry["effect_kind"] = "apply_edition"
            entry["applies_edition"] = "delight"
        elif "transform" in lower or "convert" in lower:
            for suit in _SUITS:
                if suit in lower:
                    entry["effect_kind"] = "change_suit"
                    entry["target_suit"] = suit
                    break
        elif "destroy" in lower:
            entry["effect_kind"] = "destroy_cards"

    m_cards = re.search(r"(?i)(?:up to\s+)?(\d+)\s+(?:selected\s+)?cards?", desc)
    if m_cards:
        count = max(0, min(5, int(m_cards.group(1))))
        entry["target_cards_min"] = 1 if count > 0 else 0
        entry["target_cards_max"] = count

    return entry


def _validate_entries(kind: str, entries: list[dict[str, Any]]) -> list[str]:
    if not entries:
        return []
    schema_map = {
        "informant": ("informants.schema.json", "informants"),
        "drink": ("drinks.schema.json", "drinks"),
        "wax_seal": ("wax_seals.schema.json", "wax_seals"),
    }
    schema_file, root_key = schema_map[kind]
    schema_path = SCHEMAS_DIR / schema_file
    if not schema_path.is_file():
        return [f"Missing schema {schema_file}"]
    schema_doc = json.loads(schema_path.read_text(encoding="utf-8"))
    validator = Draft202012Validator(schema_doc)
    wrapper = {"schema_version": 1, root_key: entries}
    return [f"{e.message} (at {'.'.join(str(p) for p in e.path)})" for e in validator.iter_errors(wrapper)]


def process_log(log_lines: list[str], data_dir: Path) -> tuple[dict[str, list[dict[str, Any]]], list[str]]:
    existing = {
        "informant": _load_existing_keys(data_dir, "informants.json", "informants"),
        "drink": _load_existing_keys(data_dir, "drinks.json", "drinks"),
        "wax_seal": _load_existing_keys(data_dir, "wax_seals.json", "wax_seals"),
    }
    seen_new: dict[str, set[str]] = {"informant": set(), "drink": set(), "wax_seal": set()}
    grouped: dict[str, list[dict[str, Any]]] = {"informant": [], "drink": [], "wax_seal": []}
    warnings: list[str] = []

    for lineno, line in enumerate(log_lines, start=1):
        stripped = line.strip()
        if not stripped:
            continue
        try:
            record = json.loads(stripped)
        except json.JSONDecodeError as exc:
            warnings.append(f"line {lineno}: invalid JSON ({exc})")
            continue
        if not isinstance(record, dict):
            warnings.append(f"line {lineno}: expected JSON object")
            continue

        name = str(record.get("name", "")).strip()
        if not name:
            continue
        kind = str(record.get("kind", "informant")).strip().lower()
        if kind not in grouped:
            warnings.append(f"line {lineno}: unknown kind {kind!r} for {name!r}; skipped")
            continue

        norm = _normalize_key(name)
        if norm in existing[kind] or norm in seen_new[kind]:
            continue
        seen_new[kind].add(norm)

        if kind == "informant":
            grouped[kind].append(_build_informant_entry(record))
        elif kind == "drink":
            grouped[kind].append(_build_drink_entry(record))
        else:
            grouped[kind].append(_build_wax_seal_entry(record))

    for kind, entries in grouped.items():
        for err in _validate_entries(kind, entries):
            warnings.append(f"schema validation ({kind}): {err}")

    return grouped, warnings


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Generate ready-to-paste JSON catalog entries from an unknown-item discovery JSONL log."
    )
    parser.add_argument(
        "log_file",
        nargs="?",
        default="logs/unknown_items.jsonl",
        help="Path to discovery JSONL file (default: logs/unknown_items.jsonl). Use '-' for stdin.",
    )
    parser.add_argument(
        "--data-dir",
        type=Path,
        default=None,
        help="Catalog data directory (auto-detects data/scarlet_gambit or resource/data).",
    )
    parser.add_argument(
        "--format",
        choices=("text", "json"),
        default="text",
        help="Output format (default: text).",
    )
    return parser


def main(argv: list[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    data_dir = args.data_dir or _default_data_dir()

    if args.log_file == "-":
        lines = sys.stdin.read().splitlines()
    else:
        log_path = Path(args.log_file)
        if not log_path.is_file():
            print(f"No discovery log found at {log_path} (nothing to diff).")
            return 0
        lines = log_path.read_text(encoding="utf-8").splitlines()

    grouped, warnings = process_log(lines, data_dir)

    if args.format == "json":
        print(json.dumps({"data_dir": str(data_dir), "new_entries": grouped, "warnings": warnings}, indent=2))
        return 1 if any(w.startswith("schema validation") for w in warnings) else 0

    total = sum(len(v) for v in grouped.values())
    if total == 0:
        print(f"0 new uncataloged items found (checked against {data_dir}).")
    else:
        print(f"Found {total} new uncataloged item(s) not in {data_dir}:")
        file_map = {
            "informant": "informants/",
            "drink": "drinks.json",
            "wax_seal": "wax_seals.json",
        }
        for kind, filename in file_map.items():
            entries = grouped[kind]
            if not entries:
                continue
            print(f"\n--- Paste into {data_dir / filename} ({len(entries)} item(s)) ---")
            print(json.dumps(entries, indent=2, ensure_ascii=False))

    if warnings:
        print("\nWarnings:")
        for w in warnings:
            print(f"  - {w}")
        if any(w.startswith("schema validation") for w in warnings):
            return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
