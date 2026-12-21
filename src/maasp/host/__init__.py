"""L4 composition root: runtime assembly, AgentServer IPC host, and PI v2.7+ pretask launcher."""

from .agent_server import resolve_agent_locale, run_agent_server
from .pretask import run_pretask_launch
from .runtime import DOMAIN_PLUGINS, create_runtime, register_components

__all__ = [
    "DOMAIN_PLUGINS",
    "create_runtime",
    "register_components",
    "resolve_agent_locale",
    "run_agent_server",
    "run_pretask_launch",
]
