from __future__ import annotations

from dataclasses import dataclass

# Canonical HSM anchor paths (see docs/architecture/TOPOLOGY.md & docs/game/navigation-topology.md)
ANCHOR_MAIN_WORLD = "/world/idle"
ANCHOR_CAMERA_CALIBRATED = "/world/camera_calibrated"
ANCHOR_MENU_ROOT = "/menu/root"

# Global Layer 1 MaaFramework pipeline entry nodes
SP_START_GAME = "SP_StartGame"
SP_ENSURE_MAIN_WORLD = "SP_EnsureMainWorld"
SP_GOTO_SCARLET_GAMBIT = "SP_Goto_ScarletGambit"
SP_EXIT_SCARLET_GAMBIT = "SP_Exit_ScarletGambit"
SP_GOTO_COFFEEHOUSE = "SP_Goto_Coffeehouse"
SP_EXIT_COFFEEHOUSE = "SP_Exit_Coffeehouse"
SP_CLOSE_GAME = "SP_CloseGame"
SP_CLOSE_GAME_CFG = "SP_CloseGame_Cfg"


@dataclass(frozen=True)
class NavigationTarget:
    """Global HSM mount/unmount contract for navigating into and out of a gameplay subtree."""

    id: str
    label: str
    goto_entry: str
    exit_entry: str
    subtree_anchor: str
    aliases: tuple[str, ...] = ()


GAME_TARGETS: dict[str, NavigationTarget] = {
    "scarlet-gambit": NavigationTarget(
        id="scarlet-gambit",
        label="Scarlet Gambit / 红藤秘弈",
        goto_entry=SP_GOTO_SCARLET_GAMBIT,
        exit_entry=SP_EXIT_SCARLET_GAMBIT,
        subtree_anchor="/minigames/scarlet-gambit/lobby",
        aliases=("sg", "scarlet_gambit"),
    ),
    "coffeehouse": NavigationTarget(
        id="coffeehouse",
        label="Coffeehouse / 咖啡工坊",
        goto_entry=SP_GOTO_COFFEEHOUSE,
        exit_entry=SP_EXIT_COFFEEHOUSE,
        subtree_anchor="/minigames/coffeehouse/lobby",
        aliases=("cf", "coffee", "coffee_house"),
    ),
}


def resolve_navigation_target(raw: str) -> NavigationTarget:
    """Resolve a target slug or alias (e.g. 'scarlet-gambit', 'sg') to its NavigationTarget."""
    key = raw.strip().lower()
    if key in GAME_TARGETS:
        return GAME_TARGETS[key]
    for target in GAME_TARGETS.values():
        if key in target.aliases:
            return target
    valid = ", ".join(sorted(GAME_TARGETS))
    raise ValueError(f"Unknown navigation target {raw!r}. Valid targets: {valid}")
