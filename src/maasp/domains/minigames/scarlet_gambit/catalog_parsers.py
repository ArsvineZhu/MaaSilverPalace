from __future__ import annotations

import json
from collections.abc import Mapping, Sequence
from pathlib import Path
from typing import Any

from maasp.platform.config import DEFAULT_DATA_DIR
from maasp.platform.config import PROJECT_ROOT as _REPO_ROOT

from .catalog_models import (
    ChamberEffectEntry,
    CharacterEntry,
    DifficultyEntry,
    DrinkEntry,
    EditionEntry,
    HandConditionSpec,
    HandTypeEntry,
    InformantEffectSpec,
    InformantEntry,
    InsigniaEntry,
    RngEffectSpec,
    ScalingSpec,
    WaxSealEntry,
)

DEFAULT_SCARLET_GAMBIT_DATA_DIR = DEFAULT_DATA_DIR / "scarlet_gambit"


def _has_catalog_content(candidate: Path) -> bool:
    if not candidate.is_dir():
        return False
    return (
        (candidate / "hand_types.json").is_file()
        or (candidate / "drinks.json").is_file()
        or (candidate / "ui_layout.json").is_file()
        or (candidate / "ui_layout").is_dir()
        or (candidate / "informants.json").is_file()
        or (candidate / "informants").is_dir()
    )


def _resolve_data_dir(base: Path | None, *, fallback_to_default: bool = True) -> Path:
    """Resolve a data directory, overlay root, or resource root for Scarlet Gambit catalogs.

    When ``base`` points to a MAA bundle (e.g. ``assets/resource/base``) that has no ``data/``
    subfolder or catalog files, falls back to ``DEFAULT_SCARLET_GAMBIT_DATA_DIR`` when
    ``fallback_to_default`` is True.
    """
    if base is not None:
        resolved = Path(base)
        for candidate in (
            resolved / "scarlet_gambit",
            resolved / "base" / "data",
            resolved / "data",
            resolved,
        ):
            if _has_catalog_content(candidate):
                return candidate
        if not fallback_to_default:
            return resolved / "data" if (resolved / "data").is_dir() else resolved

    for candidate in (
        DEFAULT_SCARLET_GAMBIT_DATA_DIR,
        _REPO_ROOT / "assets" / "resource" / "base" / "data",
        _REPO_ROOT / "resource" / "data",
        Path.cwd() / "data" / "scarlet_gambit",
        Path.cwd() / "resource" / "data",
    ):
        if _has_catalog_content(candidate):
            return candidate
    return DEFAULT_SCARLET_GAMBIT_DATA_DIR


def _deep_merge_dict(base: Mapping[str, Any], overlay: Mapping[str, Any]) -> dict[str, Any]:
    merged: dict[str, Any] = dict(base)
    for key, val in overlay.items():
        existing = merged.get(key)
        if isinstance(existing, Mapping) and isinstance(val, Mapping):
            merged[key] = _deep_merge_dict(existing, val)
        else:
            merged[key] = val
    return merged


def _merge_catalog_list(
    base_items: Sequence[Mapping[str, Any]],
    overlay_items: Sequence[Mapping[str, Any]],
) -> list[dict[str, Any]]:
    by_id: dict[str, dict[str, Any]] = {}
    order: list[str] = []
    for item in base_items:
        item_id = str(item.get("id", "")).strip()
        if not item_id:
            continue
        by_id[item_id] = dict(item)
        order.append(item_id)
    for item in overlay_items:
        item_id = str(item.get("id", "")).strip()
        if not item_id:
            continue
        if item_id in by_id:
            by_id[item_id] = _deep_merge_dict(by_id[item_id], item)
        else:
            by_id[item_id] = dict(item)
            order.append(item_id)
    return [by_id[k] for k in order]


def _load_json_doc(path: Path) -> dict[str, Any]:
    if not path.is_file():
        return {}
    raw = json.loads(path.read_text(encoding="utf-8"))
    return dict(raw) if isinstance(raw, dict) else {}


def _load_catalog_doc(data_dir: Path, filename: str, *, list_key: str | None = None) -> dict[str, Any]:
    """Load a catalog JSON file or merge all shards from its matching subdirectory.

    If ``data_dir / filename`` exists, loads it directly (preserving overlay compatibility).
    Otherwise, if ``data_dir / Path(filename).stem`` is a directory, merges all sorted
    ``*.json`` files inside it (concatenating ``list_key`` when provided, deep-merging dicts
    for object catalogs like ``ui_layout``).
    """
    single_path = data_dir / filename
    if single_path.is_file():
        return _load_json_doc(single_path)

    shard_dir = data_dir / single_path.stem
    if not shard_dir.is_dir():
        return {}

    merged: dict[str, Any] = {}
    collected_items: list[dict[str, Any]] = []
    for shard_path in sorted(shard_dir.glob("*.json")):
        shard_doc = _load_json_doc(shard_path)
        if not shard_doc:
            continue
        if list_key is not None:
            for k, v in shard_doc.items():
                if k == list_key:
                    if isinstance(v, Sequence) and not isinstance(v, (str, bytes)):
                        collected_items.extend(dict(x) for x in v if isinstance(x, Mapping))
                elif k not in merged:
                    merged[k] = v
        else:
            merged = _deep_merge_dict(merged, shard_doc)

    if list_key is not None:
        merged[list_key] = collected_items
    return merged


def _str_map(raw: Any) -> dict[str, str]:
    if not isinstance(raw, Mapping):
        return {}
    return {str(k): str(v) for k, v in raw.items() if isinstance(k, str) and isinstance(v, str) and v.strip()}


def _str_tuple(raw: Any) -> tuple[str, ...]:
    if not isinstance(raw, Sequence) or isinstance(raw, (str, bytes)):
        return ()
    return tuple(str(x) for x in raw if isinstance(x, str) and x.strip())


def _int_tuple(raw: Any) -> tuple[int, ...]:
    if not isinstance(raw, Sequence) or isinstance(raw, (str, bytes)):
        return ()
    out: list[int] = []
    for x in raw:
        if isinstance(x, (int, float)) and not isinstance(x, bool):
            out.append(int(x))
    return tuple(out)


def _opt_int(raw: Any) -> int | None:
    if raw is None or isinstance(raw, bool):
        return None
    if isinstance(raw, (int, float)):
        return int(raw)
    return None


def _opt_str(raw: Any) -> str | None:
    if isinstance(raw, str) and raw.strip():
        return raw.strip()
    return None


def _as_float(raw: Any, default: float = 0.0) -> float:
    if isinstance(raw, bool):
        return default
    if isinstance(raw, (int, float)):
        return float(raw)
    if isinstance(raw, str):
        try:
            return float(raw)
        except ValueError:
            return default
    return default


def _parse_hand_type(raw: Mapping[str, Any]) -> HandTypeEntry:
    return HandTypeEntry(
        id=str(raw["id"]),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        strength_rank=int(raw.get("strength_rank", 1)),
        base_chips=int(raw.get("base_chips", 0)),
        base_integrity=int(raw.get("base_integrity", 1)),
        chips_per_level=int(raw.get("chips_per_level", 0)),
        integrity_per_level=int(raw.get("integrity_per_level", 0)),
        drink_id=_opt_str(raw.get("drink_id")),
        shop_drink_base_power=float(raw.get("shop_drink_base_power", 24.0)),
    )


def _parse_drink(raw: Mapping[str, Any]) -> DrinkEntry:
    return DrinkEntry(
        id=str(raw["id"]),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        target_hand_type=str(raw.get("target_hand_type", "high_card")),
        chips_delta=int(raw.get("chips_delta", 0)),
        integrity_delta=int(raw.get("integrity_delta", 0)),
        base_cost=int(raw.get("base_cost", 3)),
        shop_base_power=float(raw.get("shop_base_power", 24.0)),
        verified=bool(raw.get("verified", False)),
    )


def _parse_insignia(raw: Mapping[str, Any]) -> InsigniaEntry:
    rng_raw = raw.get("rng_effects")
    rng_list: list[RngEffectSpec] = []
    if isinstance(rng_raw, Sequence) and not isinstance(rng_raw, (str, bytes)):
        for item in rng_raw:
            if isinstance(item, Mapping):
                rng_list.append(
                    RngEffectSpec(
                        probability=_as_float(item.get("probability"), 0.0),
                        chips=_as_float(item.get("chips"), 0.0),
                        integrity=_as_float(item.get("integrity"), 0.0),
                        x_integrity=_as_float(item.get("x_integrity"), 1.0),
                        insider_info=_as_float(item.get("insider_info"), 0.0),
                        destroy_self=bool(item.get("destroy_self", False)),
                    )
                )
    return InsigniaEntry(
        id=str(raw["id"]),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        trigger=str(raw.get("trigger", "passive")),
        chips=float(raw.get("chips", 0.0)),
        integrity=float(raw.get("integrity", 0.0)),
        x_integrity=float(raw.get("x_integrity", 1.0)),
        always_scores=bool(raw.get("always_scores", False)),
        wild_suit=bool(raw.get("wild_suit", False)),
        no_rank_no_suit=bool(raw.get("no_rank_no_suit", False)),
        rng_effects=tuple(rng_list),
        verified=bool(raw.get("verified", False)),
    )


def _parse_edition(raw: Mapping[str, Any]) -> EditionEntry:
    return EditionEntry(
        id=str(raw["id"]),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        applies_to=_str_tuple(raw.get("applies_to")) or ("card", "informant"),
        chips=float(raw.get("chips", 0.0)),
        integrity=float(raw.get("integrity", 0.0)),
        x_integrity=float(raw.get("x_integrity", 1.0)),
        shop_bonus_power=float(raw.get("shop_bonus_power", 0.0)),
        shop_synergy_bonus_power=float(raw.get("shop_synergy_bonus_power", 0.0)),
    )


def _parse_informant_effect(raw: Mapping[str, Any]) -> InformantEffectSpec:
    hc_raw = raw.get("hand_condition")
    hc: HandConditionSpec | None = None
    if isinstance(hc_raw, Mapping):
        hc = HandConditionSpec(
            mode=str(hc_raw.get("mode", "includes")),
            hand_types=_str_tuple(hc_raw.get("hand_types")),
        )

    sc_raw = raw.get("scaling")
    sc: ScalingSpec | None = None
    if isinstance(sc_raw, Mapping):
        stat = str(sc_raw.get("stat", "integrity"))
        default_init = 1.0 if stat == "x_integrity" else 0.0
        sc = ScalingSpec(
            stat=stat,
            delta=_as_float(sc_raw.get("delta"), 0.0),
            initial=_as_float(sc_raw.get("initial"), default_init),
            scope=str(sc_raw.get("scope", "run")),
            reset_on=str(sc_raw.get("reset_on", "never")),
        )

    return InformantEffectSpec(
        trigger=str(raw.get("trigger", "passive")),
        hand_condition=hc,
        suit_filter=_str_tuple(raw.get("suit_filter")),
        rank_filter=_str_tuple(raw.get("rank_filter")),
        insignia_filter=_str_tuple(raw.get("insignia_filter")),
        edition_filter=_str_tuple(raw.get("edition_filter")),
        min_distinct_ranks=int(raw.get("min_distinct_ranks", 0)),
        min_played_cards=int(raw.get("min_played_cards", 0)),
        max_played_cards=int(raw.get("max_played_cards", 0)),
        min_scoring_cards=int(raw.get("min_scoring_cards", 0)),
        max_scoring_cards=int(raw.get("max_scoring_cards", 0)),
        probability=float(raw.get("probability", 1.0)),
        chips=float(raw.get("chips", 0.0)),
        integrity=float(raw.get("integrity", 0.0)),
        x_integrity=float(raw.get("x_integrity", 1.0)),
        insider_info=float(raw.get("insider_info", 0.0)),
        scaling=sc,
        max_hand_size_delta=int(raw.get("max_hand_size_delta", 0)),
        extra_discards=int(raw.get("extra_discards", 0)),
        extra_plays=int(raw.get("extra_plays", 0)),
        adds_random_insignia=bool(raw.get("adds_random_insignia", False)),
        retriggers=int(raw.get("retriggers", 0)),
        note=str(raw.get("note", "")),
    )


def _parse_informant(raw: Mapping[str, Any]) -> InformantEntry:
    effs_raw = raw.get("effects", ())
    effects: list[InformantEffectSpec] = []
    if isinstance(effs_raw, Sequence) and not isinstance(effs_raw, (str, bytes)):
        for e in effs_raw:
            if isinstance(e, Mapping):
                effects.append(_parse_informant_effect(e))
    pwr_raw = raw.get("shop_base_power")
    shop_pwr = float(pwr_raw) if isinstance(pwr_raw, (int, float)) and not isinstance(pwr_raw, bool) else None
    return InformantEntry(
        id=str(raw["id"]),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        rarity=str(raw.get("rarity", "unknown")),
        base_cost=_opt_int(raw.get("base_cost")),
        shop_base_power=shop_pwr,
        tags=_str_tuple(raw.get("tags")),
        effects=tuple(effects),
        verified=bool(raw.get("verified", False)),
    )


def _parse_wax_seal(raw: Mapping[str, Any]) -> WaxSealEntry:
    return WaxSealEntry(
        id=str(raw["id"]),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        base_cost=_opt_int(raw.get("base_cost")),
        effect_kind=str(raw.get("effect_kind", "utility")),
        target_cards_min=int(raw.get("target_cards_min", 0)),
        target_cards_max=int(raw.get("target_cards_max", 0)),
        applies_insignia=_opt_str(raw.get("applies_insignia")),
        applies_edition=_opt_str(raw.get("applies_edition")),
        target_suit=_opt_str(raw.get("target_suit")),
        rank_delta=int(raw.get("rank_delta", 0)),
        insider_info_gain=int(raw.get("insider_info_gain", 0)),
        shop_base_power=float(raw.get("shop_base_power", 20.0)),
        synergy_tags=_str_tuple(raw.get("synergy_tags")),
        verified=bool(raw.get("verified", False)),
    )


def _parse_character(raw: Mapping[str, Any]) -> CharacterEntry:
    return CharacterEntry(
        id=str(raw["id"]),
        deck_number=int(raw.get("deck_number", 1)),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        starting_insider_info_bonus=int(raw.get("starting_insider_info_bonus", 0)),
        starting_plays_delta=int(raw.get("starting_plays_delta", 0)),
        starting_discards_delta=int(raw.get("starting_discards_delta", 0)),
        starting_hand_size_delta=int(raw.get("starting_hand_size_delta", 0)),
        max_informants_delta=int(raw.get("max_informants_delta", 0)),
        max_wax_seals_delta=int(raw.get("max_wax_seals_delta", 0)),
        starting_informant_ids=_str_tuple(raw.get("starting_informant_ids")),
        starting_wax_seal_ids=_str_tuple(raw.get("starting_wax_seal_ids")),
        verified=bool(raw.get("verified", False)),
    )


def _parse_chamber_effect(raw: Mapping[str, Any]) -> ChamberEffectEntry:
    return ChamberEffectEntry(
        id=str(raw["id"]),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        victory_reward_delta=int(raw.get("victory_reward_delta", 0)),
        target_score_multiplier=float(raw.get("target_score_multiplier", 1.0)),
        plays_delta=int(raw.get("plays_delta", 0)),
        discards_delta=int(raw.get("discards_delta", 0)),
        hand_size_delta=int(raw.get("hand_size_delta", 0)),
        reroll_cost_delta=int(raw.get("reroll_cost_delta", 0)),
        interest_cap_delta=int(raw.get("interest_cap_delta", 0)),
        verified=bool(raw.get("verified", False)),
    )


def _parse_difficulty(raw: Mapping[str, Any]) -> DifficultyEntry:
    return DifficultyEntry(
        id=str(raw["id"]),
        level=int(raw.get("level", 1)),
        roman=str(raw.get("roman", "I")),
        names=_str_map(raw.get("names")),
        descriptions=_str_map(raw.get("descriptions")),
        aliases=_str_tuple(raw.get("aliases")),
        patterns=_str_tuple(raw.get("patterns")),
        regular_rounds=int(raw.get("regular_rounds", 6)),
        intrigue_reward=_opt_int(raw.get("intrigue_reward")),
        has_scarlet_finale=bool(raw.get("has_scarlet_finale", False)),
        chamber_effect_ids=_str_tuple(raw.get("chamber_effect_ids")),
        observed_round_targets=_int_tuple(raw.get("observed_round_targets")),
        verified=bool(raw.get("verified", False)),
    )
