from __future__ import annotations

from .uri import URI_MENU_MAP_PIN, URI_WORLD_IDLE, StateURI


class NavigationStack:
    """Tracks the 2D ``STACK_VIEW`` history stack and active ``@<spot>`` spatial belief lease."""

    def __init__(self, initial_frames: tuple[StateURI, ...] = (), *, active_spot: str | None = None) -> None:
        self._frames: list[StateURI] = [f.base_uri for f in initial_frames]
        self._active_spot: str | None = active_spot.strip() if active_spot else None

    @property
    def depth(self) -> int:
        return len(self._frames)

    @property
    def frames(self) -> tuple[StateURI, ...]:
        return tuple(self._frames)

    @property
    def active_spot(self) -> str | None:
        return self._active_spot

    def peek(self) -> StateURI | None:
        """Return the top ``STACK_VIEW`` frame without popping, or ``None`` if empty."""
        return self._frames[-1] if self._frames else None

    def parent_for(self, current: StateURI) -> StateURI | None:
        """Return the parent ``StateURI`` reached by popping one ``ESC_POP`` frame from ``current``.

        - If ``current`` matches the top frame and there is a frame beneath it, return the frame beneath.
        - If ``current`` matches the sole frame on the stack, return ``URI_WORLD_IDLE``.
        - If ``current`` is not on top (e.g. a sub-view not yet pushed), return the top frame.
        """
        base = current.base_uri
        if not self._frames:
            return None
        if self._frames[-1] == base:
            return self._frames[-2] if len(self._frames) >= 2 else URI_WORLD_IDLE
        for idx in range(len(self._frames) - 1, -1, -1):
            if self._frames[idx] == base:
                return self._frames[idx - 1] if idx > 0 else URI_WORLD_IDLE
        return self._frames[-1]

    def push(self, uri: StateURI) -> None:
        """Push a ``STACK_VIEW`` URI onto the history stack (deduplicating consecutive matches)."""
        base = uri.base_uri
        if not self._frames or self._frames[-1] != base:
            self._frames.append(base)

    def pop(self) -> StateURI | None:
        """Pop and return the top frame from the stack, or ``None`` if empty."""
        return self._frames.pop() if self._frames else None

    def clear(self) -> None:
        """Clear all stacked 2D menu views."""
        self._frames.clear()

    def replace_to_world(self) -> None:
        """Reset the 2D view stack when returning to ``sp://world/idle`` (e.g. HOME_SHORTCUT)."""
        self._frames.clear()

    def grant_spot(self, spot: str) -> None:
        """Grant a spatial belief lease (e.g. ``'coffeehouse'``) after deterministic fast travel."""
        cleaned = spot.strip()
        if not cleaned:
            raise ValueError("Spatial belief spot cannot be empty.")
        self._active_spot = cleaned

    def invalidate_spot(self) -> None:
        """Invalidate the active spatial belief lease (e.g. on C3 approach failure)."""
        self._active_spot = None

    def effective_uri(self, observed_base: StateURI) -> StateURI:
        """Attach ``@active_spot`` when observing ``sp://world/idle`` with a valid belief lease."""
        if observed_base.base_uri in {URI_WORLD_IDLE, URI_MENU_MAP_PIN} and self._active_spot is not None:
            return observed_base.with_spot(self._active_spot)
        return observed_base
