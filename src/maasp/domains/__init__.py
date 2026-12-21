from __future__ import annotations

from typing import Protocol, runtime_checkable

from maasp.platform import ComponentRegistryTarget, RuntimeConfig


@runtime_checkable
class DomainPlugin(Protocol):
    """Contract implemented by every L3 domain package root.

    Each domain exports a module-level plugin instance (e.g., ``COMBAT_PLUGIN``,
    ``DAILIES_PLUGIN``, ``COFFEEHOUSE_PLUGIN``, ``SCARLET_GAMBIT_PLUGIN``) so L4
    composition/host layers can register custom recognizers and actions solely
    through the domain package root ``__init__.py``.
    """

    @property
    def domain_id(self) -> str: ...

    def register(self, target: ComponentRegistryTarget, config: RuntimeConfig) -> None: ...


__all__ = ["DomainPlugin"]
