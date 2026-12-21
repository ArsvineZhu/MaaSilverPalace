"""Typed immutable descriptors for L4 catalog capabilities, PI v2 tasks, and CLI commands."""

from __future__ import annotations

from dataclasses import dataclass
from typing import Literal

RiskClass = Literal["read_only", "safe_daily", "stamina_opt_in", "free_time_opt_in", "lifecycle"]


@dataclass(frozen=True, slots=True)
class CapabilityDescriptor:
    """Canonical declaration of an executable MaaSilverPalace capability."""

    id: str
    domain: str
    entry: str
    summary: str
    risk: RiskClass
    spends_stamina: bool = False
    spends_free_time: bool = False
    requires_foreground: bool = False
    idempotent: bool = True
    state_uri: str | None = None


@dataclass(frozen=True, slots=True)
class GroupDescriptor:
    """PI v2 interface.json task group metadata."""

    name: str
    label: str
    default_expand: bool


@dataclass(frozen=True, slots=True)
class PretaskDescriptor:
    """PI v2.7+ pretask entry executed before the main task pipeline."""

    name: str
    label: str
    description: str
    module: str
    args: tuple[str, ...] = ()
    default_enabled: bool = True


@dataclass(frozen=True, slots=True)
class TaskDescriptor:
    """PI v2 task contract mapped to a canonical pipeline entry node."""

    name: str
    group: str
    entry: str
    default_check: bool
    risk: RiskClass
    options: tuple[str, ...] = ()
    requires_cn_resource: bool = True
    spends_stamina: bool = False
    spends_free_time: bool = False


@dataclass(frozen=True, slots=True)
class CliCommandDescriptor:
    """Single source of truth for `maasp <noun> <verb>` CLI routing."""

    noun: str
    verb: str
    summary: str
    capability_id: str | None = None
    requires_opt_in_flag: str | None = None
