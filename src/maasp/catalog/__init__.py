"""Single source of truth for MaaSilverPalace capabilities, tasks, CLI commands, and PI v2 interface."""

from .builtin import (
    BUILTIN_CAPABILITIES,
    BUILTIN_CLI_COMMANDS,
    BUILTIN_GROUPS,
    BUILTIN_PRETASKS,
    BUILTIN_TASKS,
    REDLINE_OPTION_DEFAULTS,
)
from .descriptors import (
    CapabilityDescriptor,
    CliCommandDescriptor,
    GroupDescriptor,
    PretaskDescriptor,
    RiskClass,
    TaskDescriptor,
)
from .interface_compiler import (
    DEFAULT_INTERFACE_PATH,
    InterfaceDriftError,
    SafetyRedlineError,
    compile_interface_json,
    load_interface_json,
    render_interface_json,
    validate_safe_defaults,
)

__all__ = [
    "BUILTIN_CAPABILITIES",
    "BUILTIN_CLI_COMMANDS",
    "BUILTIN_GROUPS",
    "BUILTIN_PRETASKS",
    "BUILTIN_TASKS",
    "DEFAULT_INTERFACE_PATH",
    "REDLINE_OPTION_DEFAULTS",
    "CapabilityDescriptor",
    "CliCommandDescriptor",
    "GroupDescriptor",
    "InterfaceDriftError",
    "PretaskDescriptor",
    "RiskClass",
    "SafetyRedlineError",
    "TaskDescriptor",
    "compile_interface_json",
    "load_interface_json",
    "render_interface_json",
    "validate_safe_defaults",
]
