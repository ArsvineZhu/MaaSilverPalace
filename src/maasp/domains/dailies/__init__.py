from __future__ import annotations

from dataclasses import dataclass

from maasp.platform import ComponentRegistryTarget, RuntimeConfig

from .profile import (
    DEFAULT_INTERFACE_PATH,
    DEFAULT_PROFILE_SCHEMA_PATH,
    ResolvedDailyPlan,
    ResolvedProfileStep,
    build_starter_profile,
    compile_daily_profile,
    deep_merge_override,
    load_daily_profile,
    validate_profile_document,
    write_starter_profile,
)
from .registry import (
    DAILY_TASK_BY_KEY,
    DAILY_TASKS,
    DEFAULT_DAILY_TASKS,
    DailyTaskSpec,
    build_daily_entries,
    format_daily_tasks_table,
    list_daily_tasks,
    parse_daily_tasks,
)


@dataclass(frozen=True, slots=True)
class _DailiesPlugin:
    domain_id: str = "dailies"

    def register(self, target: ComponentRegistryTarget, config: RuntimeConfig) -> None:
        # Dailies are declarative pipeline tasks; no custom recognizers/actions required.
        _ = (target, config)


DAILIES_PLUGIN = _DailiesPlugin()

__all__ = [
    "DAILIES_PLUGIN",
    "DAILY_TASKS",
    "DAILY_TASK_BY_KEY",
    "DEFAULT_DAILY_TASKS",
    "DEFAULT_INTERFACE_PATH",
    "DEFAULT_PROFILE_SCHEMA_PATH",
    "DailyTaskSpec",
    "ResolvedDailyPlan",
    "ResolvedProfileStep",
    "build_daily_entries",
    "build_starter_profile",
    "compile_daily_profile",
    "deep_merge_override",
    "format_daily_tasks_table",
    "list_daily_tasks",
    "load_daily_profile",
    "parse_daily_tasks",
    "validate_profile_document",
    "write_starter_profile",
]
