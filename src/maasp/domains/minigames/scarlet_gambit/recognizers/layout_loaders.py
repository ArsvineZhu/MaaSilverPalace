from __future__ import annotations

import re
import unicodedata
from collections.abc import Mapping, Sequence
from pathlib import Path
from typing import Any

from maasp.platform.config import DEFAULT_RESOURCE_DIR

from ..catalog import CatalogRegistry


def _strip_combining_marks(text: str) -> str:
    decomposed = unicodedata.normalize("NFKD", text)
    return "".join(ch for ch in decomposed if unicodedata.category(ch) != "Mn")


def _normalize_ocr(text: str) -> str:
    cleaned = _strip_combining_marks(unicodedata.normalize("NFKC", text))
    return re.sub(r"\s+", " ", cleaned).strip().lower()


def _compact_ocr(text: str) -> str:
    cleaned = _strip_combining_marks(unicodedata.normalize("NFKC", text))
    return re.sub(r"\s+", "", cleaned).lower()


def load_character_specs(resource_dir: Path | None = None) -> list[dict[str, Any]]:
    """Load character definitions from CatalogRegistry (`resource/data/characters.json`)."""
    registry = CatalogRegistry.load(resource_dir or DEFAULT_RESOURCE_DIR)
    return [
        {
            "id": ch.id,
            "deck_number": ch.deck_number,
            "names": dict(ch.names),
            "descriptions": dict(ch.descriptions),
            "aliases": list(ch.aliases),
            "patterns": list(ch.patterns),
            "starting_insider_info_bonus": ch.starting_insider_info_bonus,
            "starting_plays_delta": ch.starting_plays_delta,
            "starting_discards_delta": ch.starting_discards_delta,
            "starting_hand_size_delta": ch.starting_hand_size_delta,
            "max_informants_delta": ch.max_informants_delta,
            "max_wax_seals_delta": ch.max_wax_seals_delta,
        }
        for ch in registry.characters.values()
    ]


def load_difficulty_specs(resource_dir: Path | None = None) -> dict[int, dict[str, Any]]:
    """Load difficulty definitions keyed by level (1..8) from CatalogRegistry."""
    registry = CatalogRegistry.load(resource_dir or DEFAULT_RESOURCE_DIR)
    return {
        diff.level: {
            "id": diff.id,
            "level": diff.level,
            "roman": diff.roman,
            "regular_rounds": diff.regular_rounds,
            "has_scarlet_finale": diff.has_scarlet_finale,
            "observed_round_targets": list(diff.observed_round_targets),
        }
        for diff in registry.difficulties.values()
    }


def load_edition_tokens(resource_dir: Path | None = None) -> dict[str, tuple[str, ...]]:
    """Load bilingual edition names/aliases from CatalogRegistry (`resource/data/insignias.json`)."""
    registry = CatalogRegistry.load(resource_dir or DEFAULT_RESOURCE_DIR)
    out: dict[str, tuple[str, ...]] = {}
    for ed in registry.editions.values():
        tokens: list[str] = [ed.id, *ed.names.values(), *ed.aliases]
        out[ed.id] = tuple(dict.fromkeys(tokens))
    return out


def match_character_from_texts(
    texts: Sequence[str],
    characters: Sequence[Mapping[str, Any]],
) -> dict[str, Any] | None:
    """Resolve a character entry from bilingual Lobby OCR texts (name/pattern + passive description)."""
    joined = " ".join(t for t in texts if t.strip())
    if not joined:
        return None
    norm = _normalize_ocr(joined)
    compact = _compact_ocr(joined)

    # 1. Exact ID, regex patterns, names, and aliases first
    for ch in characters:
        cid = str(ch.get("id", ""))
        if cid and _compact_ocr(cid) == compact:
            return dict(ch)
        for pat_str in ch.get("patterns", ()):
            pat = re.compile(str(pat_str), re.IGNORECASE)
            if pat.search(norm) or pat.search(compact):
                return dict(ch)
        names = ch.get("names", {})
        if isinstance(names, Mapping):
            for name_val in names.values():
                nv = _compact_ocr(str(name_val))
                if nv and nv in compact:
                    return dict(ch)
        for alias in ch.get("aliases", ()):
            av = _compact_ocr(str(alias))
            if av and av in compact:
                return dict(ch)

    # 2. Fallback: passive description overlap (handles bright portrait backgrounds obscuring title, e.g. 02 Alf)
    ocr_tokens = {
        tok for tok in re.findall(r"[a-z0-9]+|[\u4e00-\u9fff]+", norm) if len(tok) >= 3 or not tok.isascii()
    }
    best_char: dict[str, Any] | None = None
    best_score = 0.0
    for ch in characters:
        descs = ch.get("descriptions", {})
        if not isinstance(descs, Mapping):
            continue
        for desc_val in descs.values():
            desc_norm = _normalize_ocr(str(desc_val))
            desc_compact = _compact_ocr(str(desc_val))
            if not desc_compact:
                continue
            # Direct phrase match across 12+ character spans
            overlap_chars = 0
            for raw_line in texts:
                line_c = _compact_ocr(raw_line)
                if len(line_c) >= 6 and line_c in desc_compact:
                    overlap_chars += len(line_c)
            desc_tokens = {
                tok
                for tok in re.findall(r"[a-z0-9]+|[\u4e00-\u9fff]+", desc_norm)
                if len(tok) >= 3 or not tok.isascii()
            }
            shared = len(ocr_tokens & desc_tokens)
            score = overlap_chars * 2.0 + shared * 3.0
            if score > best_score:
                best_score = score
                best_char = dict(ch)

    if best_char is not None and best_score >= 12.0:
        return best_char
    return None


def resolve_character_spec(
    query: str | int | None,
    characters: Sequence[Mapping[str, Any]],
) -> dict[str, Any] | None:
    """Resolve CLI/option character query (1..6, '05_argos', 'Argos', '阿芙', etc.) to character spec."""
    if query is None:
        return None
    if isinstance(query, int):
        for ch in characters:
            if int(ch.get("deck_number", -1)) == query:
                return dict(ch)
        return None

    raw = str(query).strip()
    if not raw or raw.lower() == "auto":
        return None
    if raw.isdigit():
        return resolve_character_spec(int(raw), characters)

    norm = _compact_ocr(raw)
    for ch in characters:
        if _compact_ocr(str(ch.get("id", ""))) == norm:
            return dict(ch)
    return match_character_from_texts([raw], characters)
