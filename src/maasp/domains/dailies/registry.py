from __future__ import annotations

from dataclasses import dataclass
from typing import Any

from maasp.ariadne import SP_ENSURE_MAIN_WORLD


@dataclass(frozen=True)
class DailyTaskSpec:
    """Declarative metadata for a Layer 2 zero-stamina daily routine."""

    key: str
    entry: str
    label: str
    hsm_path: str
    zero_stamina: bool = True
    paid_currency_safe: bool = True
    default_enabled: bool = True
    description: str = ""

    def to_dict(self) -> dict[str, Any]:
        return {
            "key": self.key,
            "entry": self.entry,
            "label": self.label,
            "hsm_path": self.hsm_path,
            "zero_stamina": self.zero_stamina,
            "paid_currency_safe": self.paid_currency_safe,
            "default_enabled": self.default_enabled,
            "description": self.description,
        }


# Ordered by recommended player daily workflow:
# base claims (mail, estate) -> activity & pass wrap-up (todo, pass);
# volatile launch/version events stay opt-in (default_enabled=False).
DAILY_TASKS: tuple[DailyTaskSpec, ...] = (
    DailyTaskSpec(
        key="mail",
        entry="SP_ClaimMail",
        label="Claim Mail / 领取邮件",
        hsm_path="/menu/mail",
        default_enabled=True,
        description="Claim unread mail attachments via ESC menu.",
    ),
    DailyTaskSpec(
        key="estate",
        entry="SP_ClaimEstate",
        label="Claim Estate / 领取产业收益",
        hsm_path="/menu/estate",
        default_enabled=True,
        description="Collect free daily estate income without spending stamina.",
    ),
    DailyTaskSpec(
        key="todo",
        entry="SP_ClaimTodo",
        label="Claim Todo / 领取待办奖励",
        hsm_path="/menu/todo",
        default_enabled=True,
        description="Claim completed daily activity and roam todo milestones.",
    ),
    DailyTaskSpec(
        key="pass",
        entry="SP_ClaimPass",
        label="Claim Pass / 领取侦探行令",
        hsm_path="/menu/pass",
        default_enabled=True,
        description="Claim free Detective Pass chronicles and rewards (strictly avoids paid unlock).",
    ),
    DailyTaskSpec(
        key="events",
        entry="SP_ClaimEvents",
        label="Claim Events / 版本活动签到",
        hsm_path="/menu/events",
        default_enabled=False,
        description="Opt-in version/opening event check-in (excluded from default due to rotating tabs).",
    ),
    DailyTaskSpec(
        key="bounties",
        entry="SP_RunBounties",
        label="Run Bounties / 悬赏缉录",
        hsm_path="/menu/bounties",
        zero_stamina=True,
        paid_currency_safe=True,
        default_enabled=False,
        description="Opt-in zero-stamina Bounties (sub-nodes -> Big Bounty -> automatic rewards).",
    ),
    DailyTaskSpec(
        key="hilbert",
        entry="SP_RunHilbert",
        label="Run Hilbert / 希尔伯特旅馆",
        hsm_path="/combat/hilbert",
        zero_stamina=True,
        paid_currency_safe=True,
        default_enabled=False,
        description="Opt-in zero-stamina Hilbert Hotel enclosed roguelike rooms.",
    ),
    DailyTaskSpec(
        key="stamina",
        entry="SP_ClaimStamina",
        label="Combat Stamina / 历练清体力",
        hsm_path="/menu/todo/trials",
        zero_stamina=False,
        paid_currency_safe=True,
        default_enabled=False,
        description="Opt-in bounded-arena 3D combat stamina trials (0-stamina safe until explicitly enabled).",
    ),
)

DAILY_TASK_BY_KEY: dict[str, DailyTaskSpec] = {spec.key: spec for spec in DAILY_TASKS}
DEFAULT_DAILY_TASKS: tuple[str, ...] = tuple(spec.key for spec in DAILY_TASKS if spec.default_enabled)


def parse_daily_tasks(raw: str) -> list[str]:
    """Parse a comma-separated list of daily task keys or explicit SP_* pipeline entry nodes."""
    entries: list[str] = []
    for token in raw.split(","):
        cleaned = token.strip()
        if not cleaned:
            continue
        low = cleaned.lower()
        if low in DAILY_TASK_BY_KEY:
            entries.append(DAILY_TASK_BY_KEY[low].entry)
        elif cleaned.startswith("SP_"):
            entries.append(cleaned)
        else:
            valid = ", ".join(spec.key for spec in DAILY_TASKS)
            raise ValueError(f"Unknown daily task {cleaned!r}. Valid keys: {valid} (or SP_* node name).")
    if not entries:
        raise ValueError("At least one daily task must be specified.")
    return entries


def build_daily_entries(tasks_csv: str, *, return_world: bool = False) -> list[str]:
    """Resolve daily task specs and optionally append the /world/idle reset anchor."""
    entries = parse_daily_tasks(tasks_csv)
    if return_world and SP_ENSURE_MAIN_WORLD not in entries:
        entries.append(SP_ENSURE_MAIN_WORLD)
    return entries


def list_daily_tasks() -> list[dict[str, Any]]:
    """Return structured metadata for all registered daily tasks."""
    return [spec.to_dict() for spec in DAILY_TASKS]


def format_daily_tasks_table() -> str:
    """Format registered zero-stamina daily tasks and safety metadata for CLI display."""
    default_csv = ",".join(DEFAULT_DAILY_TASKS)
    lines = [
        f"Available Daily Tasks (default: {default_csv} — 0-stamina & free-only):",
        "",
        f"  {'TASK':<8} {'ENTRY NODE':<16} {'DEFAULT':<8} {'HSM PATH':<14} {'SAFETY':<22} DESCRIPTION",
        f"  {'-' * 8} {'-' * 16} {'-' * 8} {'-' * 14} {'-' * 22} {'-' * 40}",
    ]
    for spec in DAILY_TASKS:
        safety_parts: list[str] = []
        safety_parts.append("0-stamina" if spec.zero_stamina else "spends-stamina")
        safety_parts.append("free-only" if spec.paid_currency_safe else "paid-guard")
        safety = ", ".join(safety_parts)
        default_tag = "yes" if spec.default_enabled else "opt-in"
        lines.append(
            f"  {spec.key:<8} {spec.entry:<16} {default_tag:<8} "
            f"{spec.hsm_path:<14} {safety:<22} {spec.description}"
        )
    lines.append("")
    lines.append("Opt-in limited events:")
    lines.append(f"  maasp daily --tasks {default_csv},events --return-world")
    lines.append("")
    lines.append("Opt-in stamina & minigame subcommands:")
    lines.append(
        "  daily stamina list                  List all 24 stamina trials from resource/data/stamina_stages.json"
    )
    lines.append(
        "  daily stamina run --dry-run         Validate opt-in bounded-arena combat stamina configuration"
    )
    lines.append(
        "  daily minigame sg run               Run Scarlet Gambit automation (0 Free Time by default)"
    )
    lines.append(
        "  daily minigame sg analyze           Offline recognize & solve a 1280x720 Scarlet Gambit screenshot"
    )
    lines.append(
        "  daily minigame coffeehouse run      Run Coffeehouse zero-OCR automation (0 Free Time by default)"
    )
    lines.append(
        "  daily minigame coffeehouse analyze  Offline zero-OCR analysis on a 1280x720 Coffeehouse screenshot"
    )
    return "\n".join(lines)
