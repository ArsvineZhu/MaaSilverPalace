"""MaaFramework 6.0 AgentServer IPC host (sole src/ owner of maa.agent.agent_server per AG-03)."""

from __future__ import annotations

import os
import sys
from pathlib import Path

from maasp.platform.config import PROJECT_ROOT, RuntimeConfig

from .runtime import register_components


def resolve_agent_locale(explicit_locale: str | None = None) -> str | None:
    """Resolve preferred OCR locale from explicit CLI arg or PI v2 environment variables."""
    if explicit_locale:
        return explicit_locale.strip().lower()
    pi_resource = os.environ.get("PI_RESOURCE", "").strip().lower()
    if "cn" in pi_resource or "zh" in pi_resource:
        return "zh_cn"
    if "en" in pi_resource or "global" in pi_resource:
        return "en_us"
    pi_lang = os.environ.get("PI_CLIENT_LANGUAGE", "").strip().lower()
    if pi_lang.startswith("zh"):
        return "zh_cn"
    if pi_lang.startswith("en"):
        return "en_us"
    return None


def run_agent_server(
    socket_id: str,
    config: RuntimeConfig | None = None,
    *,
    user_data_dir: Path | None = None,
    locale: str | None = None,
) -> int:
    """Start the MaaFramework 6.0 PI v2 AgentServer IPC daemon on `socket_id`."""
    # Lazy import: importing AgentServer switches the MaaFW C library into AgentServer mode.
    from maa.agent.agent_server import AgentServer
    from maa.toolkit import Toolkit

    resolved_dir = user_data_dir or Path(os.environ.get("PI_USER_DATA_DIR") or PROJECT_ROOT)
    resolved_dir.mkdir(parents=True, exist_ok=True)
    Toolkit.init_option(resolved_dir)

    resolved_locale = resolve_agent_locale(locale) or "zh_cn"
    cfg = config or RuntimeConfig(user_dir=resolved_dir, locale=resolved_locale)
    register_components(AgentServer, cfg)

    if not AgentServer.start_up(socket_id):
        print(f"Failed to start MaaAgentServer on socket {socket_id!r}.", file=sys.stderr)
        return 1

    try:
        AgentServer.join()
    finally:
        AgentServer.shut_down()
    return 0
