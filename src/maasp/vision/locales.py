"""Open N-locale text resolution and script-aware Unicode normalization (Layer 1 Vision)."""

from __future__ import annotations

import re
import unicodedata
from collections.abc import Mapping, Sequence
from dataclasses import dataclass

LocaleTag = str

_STRIP_PUNCT_RE = re.compile(r"[\s·•:：/\\|_\-\[\]()（）<>\"'`~!@#$%^&*+=,?，。！？；、]+")


def normalize_locale_tag(tag: str) -> LocaleTag:
    """Normalize a BCP-47 or underscore locale tag (e.g., ``ja-JP`` -> ``ja_jp``)."""
    cleaned = tag.strip().replace("-", "_").lower()
    if not cleaned:
        raise ValueError("Locale tag must be non-empty")
    return cleaned


def normalize_vision_text(raw: str) -> str:
    """Normalize multilingual OCR output (Hanzi, Kana, Hangul, Latin, Cyrillic) for matching."""
    if not raw:
        return ""
    compat = unicodedata.normalize("NFKC", raw)
    decomposed = unicodedata.normalize("NFKD", compat)
    no_marks = "".join(ch for ch in decomposed if not unicodedata.combining(ch))
    return _STRIP_PUNCT_RE.sub("", no_marks).casefold()


@dataclass(frozen=True, slots=True)
class LocaleChain:
    """Open N-locale fallback chain (``active -> fallbacks -> base``) with zero 2-locale lock-in."""

    active: LocaleTag = "zh_cn"
    fallbacks: tuple[LocaleTag, ...] = ("zh_cn", "en_us")

    def __post_init__(self) -> None:
        norm_active = normalize_locale_tag(self.active)
        norm_fb = tuple(normalize_locale_tag(item) for item in self.fallbacks if item.strip())
        object.__setattr__(self, "active", norm_active)
        object.__setattr__(self, "fallbacks", norm_fb)

    @property
    def ordered(self) -> tuple[LocaleTag, ...]:
        """Return deduplicated locale lookup order ending with universal ``base``."""
        seen: list[LocaleTag] = []
        for code in (self.active, *self.fallbacks, "base", "*"):
            if code not in seen:
                seen.append(code)
        return tuple(seen)

    def resolve_terms(
        self,
        terms: Mapping[str, Sequence[str]] | Sequence[str],
        *,
        include_fallbacks: bool = True,
    ) -> tuple[str, ...]:
        """Resolve candidate OCR match strings from either a locale map or flat term sequence."""
        if not isinstance(terms, Mapping):
            return tuple(str(item).strip() for item in terms if str(item).strip())

        normalized_map: dict[str, Sequence[str]] = {
            (k if k in {"*", "base"} else normalize_locale_tag(k)): v for k, v in terms.items()
        }
        lookup_codes = self.ordered if include_fallbacks else (self.active, "base", "*")
        collected: list[str] = []
        for code in lookup_codes:
            bucket = normalized_map.get(code, ())
            for raw_term in bucket:
                text = str(raw_term).strip()
                if text and text not in collected:
                    collected.append(text)
        # If an unlisted locale map has entries under other locales, append them last if requested.
        if include_fallbacks:
            for bucket in normalized_map.values():
                for raw_term in bucket:
                    text = str(raw_term).strip()
                    if text and text not in collected:
                        collected.append(text)
        return tuple(collected)
