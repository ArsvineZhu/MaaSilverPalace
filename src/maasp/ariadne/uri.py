from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass, field
from enum import StrEnum
from typing import Any


class NodeKind(StrEnum):
    """Classification of a navigation graph state node."""

    ANCHOR = "anchor"
    STACK_VIEW = "stack_view"
    OVERLAY = "overlay"
    BLANK = "blank"
    TRAP = "trap"


class TriggerKind(StrEnum):
    """Input mechanism used to traverse a directed transition edge."""

    CLICK = "click"
    KEY = "key"
    HOME_SHORTCUT = "home_shortcut"
    ESC_POP = "esc_pop"
    FAST_TRAVEL = "fast_travel"
    C3_APPROACH = "c3_approach"


@dataclass(frozen=True, slots=True)
class StateURI:
    """Canonical navigation state identifier with optional ``@<spot>`` spatial belief lease."""

    raw: str
    scheme: str
    domain: str
    path: str
    spot: str | None = None

    @classmethod
    def parse(cls, text: str) -> StateURI:
        """Parse ``sp://<domain>/<path>[@<spot>]`` or ``about:blank`` into a ``StateURI``."""
        cleaned = text.strip()
        if not cleaned:
            raise ValueError("StateURI cannot be empty.")
        if cleaned == "about:blank":
            return cls(raw="about:blank", scheme="about", domain="", path="blank", spot=None)
        if "://" not in cleaned:
            raise ValueError(f"Invalid StateURI {text!r}: expected 'sp://' scheme or 'about:blank'.")
        scheme, rest = cleaned.split("://", 1)
        scheme_l = scheme.lower()
        if scheme_l != "sp":
            raise ValueError(f"Unsupported StateURI scheme {scheme!r} in {text!r}.")

        spot: str | None = None
        if "@" in rest:
            rest, spot_part = rest.split("@", 1)
            spot = spot_part.strip() or None
            if spot is None:
                raise ValueError(f"Empty '@spot' suffix in StateURI {text!r}.")

        rest = rest.strip("/")
        if not rest:
            raise ValueError(f"Missing domain in StateURI {text!r}.")
        if "/" in rest:
            domain, path = rest.split("/", 1)
            path = path.strip("/")
        else:
            domain, path = rest, ""

        domain_l = domain.lower().replace("-", "_")
        path_l = path.lower().replace("-", "_")
        base = f"{scheme_l}://{domain_l}/{path_l}" if path_l else f"{scheme_l}://{domain_l}"
        canonical_raw = f"{base}@{spot}" if spot is not None else base
        return cls(raw=canonical_raw, scheme=scheme_l, domain=domain_l, path=path_l, spot=spot)

    @property
    def base_uri(self) -> StateURI:
        """Return the same URI without any ``@<spot>`` spatial belief lease."""
        if self.spot is None:
            return self
        base = f"{self.scheme}://{self.domain}/{self.path}" if self.path else f"{self.scheme}://{self.domain}"
        return StateURI(raw=base, scheme=self.scheme, domain=self.domain, path=self.path, spot=None)

    def with_spot(self, spot: str | None) -> StateURI:
        """Return a copy of this URI with the given ``@<spot>`` lease (or stripped if ``None``)."""
        if self.is_blank:
            if spot is not None:
                raise ValueError("Cannot attach a spatial belief spot to about:blank.")
            return self
        clean_spot = spot.strip() if spot is not None else None
        if clean_spot == "":
            clean_spot = None
        if clean_spot == self.spot:
            return self
        base = self.base_uri.raw
        raw = f"{base}@{clean_spot}" if clean_spot is not None else base
        return StateURI(raw=raw, scheme=self.scheme, domain=self.domain, path=self.path, spot=clean_spot)

    @property
    def is_world(self) -> bool:
        return self.scheme == "sp" and self.domain == "world"

    @property
    def is_menu(self) -> bool:
        return self.scheme == "sp" and self.domain == "menu"

    @property
    def is_menu_root(self) -> bool:
        return self.is_menu and (self.path == "root" or self.path.startswith("root/"))

    @property
    def is_blank(self) -> bool:
        return self.scheme == "about" and self.path == "blank"

    def matches(self, target: StateURI) -> bool:
        """Match ``target`` honoring ``@spot`` lease rules.

        If ``target.spot is None``, any spot on the same ``base_uri`` satisfies ``target``.
        If ``target.spot is not None``, both ``base_uri`` and ``spot`` must match exactly.
        """
        if self.base_uri != target.base_uri:
            return False
        if target.spot is None:
            return True
        return self.spot == target.spot

    def __str__(self) -> str:
        return self.raw


@dataclass(frozen=True, slots=True)
class TransitionEdge:
    """Directed weighted edge in the Ariadne navigation state graph."""

    from_uri: StateURI
    to_uri: StateURI
    trigger_kind: TriggerKind
    cost: float
    trigger_param: Mapping[str, Any] = field(default_factory=dict)
    expected_uris: tuple[StateURI, ...] = ()
    pushes_history: bool = False
    replaces_stack_to_world: bool = False
    grants_spot: str | None = None


# Canonical StateURI constants
URI_BLANK = StateURI.parse("about:blank")
URI_BOOT_LOGIN = StateURI.parse("sp://boot/login")
URI_BOOT_LOADING = StateURI.parse("sp://boot/loading")
URI_BOOT_MONTHLY_CARD = StateURI.parse("sp://boot/monthly_card")
URI_WORLD_IDLE = StateURI.parse("sp://world/idle")
URI_WORLD_COFFEEHOUSE = StateURI.parse("sp://world/idle@coffeehouse")
URI_WORLD_SCARLET_GAMBIT = StateURI.parse("sp://world/idle@scarlet_gambit")
URI_WORLD_TRIAL_FUND_RAISING = StateURI.parse("sp://world/idle@trial.fund_raising")
URI_MENU_ROOT_P1 = StateURI.parse("sp://menu/root/p1")
URI_MENU_ROOT_P2 = StateURI.parse("sp://menu/root/p2")
URI_MENU_SETTINGS = StateURI.parse("sp://menu/settings")
URI_MENU_MAIL = StateURI.parse("sp://menu/mail")
URI_MENU_TODO = StateURI.parse("sp://menu/todo")
URI_MENU_CITY_TRENDS = StateURI.parse("sp://menu/city_trends")
URI_MENU_DETECTIVE_PASS = StateURI.parse("sp://menu/detective_pass")
URI_MENU_ESTATE = StateURI.parse("sp://menu/estate")
URI_MENU_EVENTS = StateURI.parse("sp://menu/events")
URI_MENU_MAP_PIN = StateURI.parse("sp://menu/map_pin")
URI_MINIGAME_COFFEEHOUSE = StateURI.parse("sp://minigame/coffeehouse")
URI_MINIGAME_SCARLET_GAMBIT = StateURI.parse("sp://minigame/scarlet_gambit")
URI_COMBAT_TRIAL_MENU = StateURI.parse("sp://combat/trial_menu")
URI_COMBAT_ARENA = StateURI.parse("sp://combat/arena")
URI_OVERLAY_REWARD = StateURI.parse("sp://overlay/reward")
URI_OVERLAY_REFILL_TRAP = StateURI.parse("sp://overlay/refill_trap")

# MaaFramework pipeline task / action / anchor constants
SP_START_GAME = "SP_StartGame"
SP_ARIADNE_GOTO = "SP_AriadneGoto"
SP_ENSURE_MAIN_WORLD = "SP_EnsureMainWorld"
SP_GOTO_SCARLET_GAMBIT = "SP_Goto_ScarletGambit"
SP_EXIT_SCARLET_GAMBIT = "SP_Exit_ScarletGambit"
SP_GOTO_COFFEEHOUSE = "SP_Goto_Coffeehouse"
SP_EXIT_COFFEEHOUSE = "SP_Exit_Coffeehouse"
ANCHOR_MAIN_WORLD = "/world/idle"
ANCHOR_CAMERA_CALIBRATED = "/world/camera_calibrated"

_FRIENDLY_TARGETS: dict[str, StateURI] = {
    "main-world": URI_WORLD_IDLE,
    "main_world": URI_WORLD_IDLE,
    "world": URI_WORLD_IDLE,
    "coffeehouse": URI_MINIGAME_COFFEEHOUSE,
    "coffee": URI_MINIGAME_COFFEEHOUSE,
    "coffee_house": URI_MINIGAME_COFFEEHOUSE,
    "cf": URI_MINIGAME_COFFEEHOUSE,
    "scarlet-gambit": URI_MINIGAME_SCARLET_GAMBIT,
    "scarlet_gambit": URI_MINIGAME_SCARLET_GAMBIT,
    "sg": URI_MINIGAME_SCARLET_GAMBIT,
    "settings": URI_MENU_SETTINGS,
    "mail": URI_MENU_MAIL,
    "todo": URI_MENU_TODO,
    "detective-pass": URI_MENU_DETECTIVE_PASS,
    "detective_pass": URI_MENU_DETECTIVE_PASS,
    "pass": URI_MENU_DETECTIVE_PASS,
    "city-trends": URI_MENU_CITY_TRENDS,
    "city_trends": URI_MENU_CITY_TRENDS,
    "estate": URI_MENU_ESTATE,
    "city-estate": URI_MENU_ESTATE,
    "city_estate": URI_MENU_ESTATE,
    "events": URI_MENU_EVENTS,
    "city-events": URI_MENU_EVENTS,
    "city_events": URI_MENU_EVENTS,
    "combat-trial": URI_COMBAT_TRIAL_MENU,
    "combat_trial": URI_COMBAT_TRIAL_MENU,
    "trial-menu": URI_COMBAT_TRIAL_MENU,
    "trial_menu": URI_COMBAT_TRIAL_MENU,
    "trials": URI_COMBAT_TRIAL_MENU,
}


def resolve_navigation_target(name_or_uri: str) -> StateURI:
    """Resolve a friendly slug or canonical ``sp://...`` / ``about:blank`` URI."""
    cleaned = name_or_uri.strip()
    lower = cleaned.lower()
    if lower in _FRIENDLY_TARGETS:
        return _FRIENDLY_TARGETS[lower]
    if lower.startswith("sp://") or lower == "about:blank":
        return StateURI.parse(cleaned)
    valid = ", ".join(
        sorted(
            {
                k
                for k in _FRIENDLY_TARGETS
                if "-" in k or k in {"settings", "mail", "todo", "estate", "events"}
            }
        )
    )
    raise ValueError(f"Unknown navigation target {name_or_uri!r}. Expected URI or one of: {valid}.")
