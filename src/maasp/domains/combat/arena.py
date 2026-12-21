from __future__ import annotations

import re
import time
from collections.abc import Callable, Sequence
from contextlib import AbstractContextManager, nullcontext
from typing import Any, Protocol

import cv2
import numpy as np
from maa.controller import Controller

from maasp.ariadne import AutomationSettingsProfile, SettingsGuard
from maasp.c3 import Actuators3C, CameraServo, MoveDirection, load_c3_layout
from maasp.platform import InputBus, OcrEntry, OcrReader, normalize_ocr_text
from maasp.platform.controller import capture_frame
from maasp.platform.telemetry import RunTelemetry, StuckStateTracker
from maasp.vision import VisionEngine

from .catalog import StaminaStageCatalog, load_stamina_catalog
from .models import (
    ArenaState,
    Box,
    CombatConfig,
    CombatRunResult,
    CombatStopReason,
    Point,
    StaminaStageEntry,
)

_VK_ESC = 0x1B
_STAMINA_RATIO_RE = re.compile(r"(\d{1,4})\s*/\s*(\d{2,4})")
_PROGRESS_PCT_RE = re.compile(r"\d{1,3}%")

DEFAULT_COMBAT_CONFIG = CombatConfig()


class ArenaExtensionHook(Protocol):
    """Optional extension hook for bounded-arena modes (e.g., future `希尔伯特旅馆` wave/score rules)."""

    def should_continue_after_victory(
        self,
        *,
        runs_completed: int,
        stamina_remaining: int | None,
        stage: StaminaStageEntry,
    ) -> bool | None:
        """Return True/False to override default stamina/max_runs retry policy, or None for default."""
        ...

    def on_combat_tick(self, *, tick_index: int, controls: Actuators3C) -> None:
        """Optional hook called before each simplified combat burst inside an active wave."""
        ...


# ---------------------------------------------------------------------------
# Pure OCR parsers, affordability guardrails, and frame classification
# ---------------------------------------------------------------------------


def parse_stamina_counter(text: str) -> tuple[int, int] | None:
    """Parse natural stamina counter text such as `'88/240'` into `(current, maximum)`."""
    match = _STAMINA_RATIO_RE.search(text)
    if not match:
        return None
    current, maximum = int(match.group(1)), int(match.group(2))
    if maximum < 60 or maximum > 1000 or current > 9999:
        return None
    return (current, maximum)


def parse_weekly_attempts(text: str) -> tuple[int, int] | None:
    """Parse weekly reward attempts text such as `'本周可收取奖励次数:0/3'` into `(remaining, total)`."""
    match = re.search(r"(\d+)\s*/\s*(\d+)", text)
    if not match:
        return None
    remaining, total = int(match.group(1)), int(match.group(2))
    if total <= 0 or total > 20 or remaining > total:
        return None
    return (remaining, total)


def can_afford_next_run(
    current_stamina: int | None,
    stage_cost: int,
    min_stamina_reserve: int,
) -> bool:
    """Return True iff executing another run keeps natural stamina >= `min_stamina_reserve`."""
    if stage_cost <= 0:
        return True
    if current_stamina is None:
        return False
    return current_stamina >= stage_cost and (current_stamina - stage_cost) >= max(0, min_stamina_reserve)


def compute_frame_fingerprint(frame_bgr: np.ndarray) -> bytes:
    """Compute a fast, deterministic 32x18 grayscale fingerprint for StuckStateTracker."""
    small = cv2.resize(frame_bgr, (32, 18), interpolation=cv2.INTER_AREA)
    gray = cv2.cvtColor(small, cv2.COLOR_BGR2GRAY) if small.ndim == 3 else small
    return bytes((gray // 16).astype(np.uint8).tobytes())


def _entries_text(entries: Sequence[OcrEntry]) -> str:
    return " ".join(text for _, text in entries)


def _match_keywords(text: str, keywords: Sequence[str]) -> bool:
    norm = normalize_ocr_text(text)
    return bool(norm) and any(normalize_ocr_text(kw) in norm for kw in keywords if kw)


def _find_keyword_center(entries: Sequence[OcrEntry], keywords: Sequence[str]) -> Point | None:
    norm_kws = [normalize_ocr_text(kw) for kw in keywords if kw]
    for box, text in entries:
        norm = normalize_ocr_text(text)
        if any(kw in norm for kw in norm_kws):
            return (box[0] + box[2] // 2, box[1] + box[3] // 2)
    return None


def classify_arena_state(
    frame_bgr: np.ndarray,
    ocr_fn: OcrReader,
    catalog: StaminaStageCatalog,
) -> tuple[ArenaState, dict[str, Any]]:
    """Classify the current bounded-arena 3D combat frame using externalized ROIs & bilingual keywords."""
    meta: dict[str, Any] = {}

    def read_roi(name: str) -> list[OcrEntry]:
        roi: Box = catalog.arena_roi(name)
        return ocr_fn(frame_bgr, roi)

    parsed_stamina = parse_stamina_counter(_entries_text(read_roi("stamina_counter")))
    if parsed_stamina is not None:
        meta["stamina"], meta["stamina_max"] = parsed_stamina

    # 1. Hard safety priority: Stamina Refill Modal Guard (NEVER confirm!)
    if _match_keywords(_entries_text(read_roi("refill_modal")), catalog.arena_keywords("refill_guard")):
        return ArenaState.REFILL_GUARD, meta

    # 2. Reward claim prompt & Victory / Defeat settlement overlays
    settlement_entries = read_roi("settlement_actions")
    banner_text = _entries_text(read_roi("banner"))
    combined = f"{banner_text} {_entries_text(settlement_entries)}"

    retry_xy = _find_keyword_center(settlement_entries, catalog.arena_keywords("retry"))
    exit_xy = _find_keyword_center(settlement_entries, catalog.arena_keywords("exit"))
    claim_xy = _find_keyword_center(settlement_entries, catalog.arena_keywords("claim_rewards"))
    if retry_xy is not None:
        meta["retry_xy"] = retry_xy
    if exit_xy is not None:
        meta["exit_xy"] = exit_xy
    if claim_xy is not None:
        meta["claim_xy"] = claim_xy

    if _match_keywords(combined, catalog.arena_keywords("defeat")):
        return ArenaState.DEFEAT, meta
    if _match_keywords(combined, catalog.arena_keywords("claim_rewards")):
        return ArenaState.CLAIM_REWARDS, meta
    if _match_keywords(combined, catalog.arena_keywords("victory")) or (
        retry_xy is not None and exit_xy is not None
    ):
        return ArenaState.VICTORY, meta

    # 3. Loading screen
    loading_text = _entries_text(read_roi("loading"))
    if _match_keywords(loading_text, catalog.arena_keywords("loading")) or _PROGRESS_PCT_RE.search(
        loading_text
    ):
        return ArenaState.LOADING, meta

    # 4. In-arena interact prompt to trigger wave/trial start ([F] 开启历练)
    if _match_keywords(_entries_text(read_roi("interact_prompt")), catalog.arena_keywords("interact_start")):
        return ArenaState.INTERACT_START, meta

    # 5. Active combat HUD vs Main World idle HUD
    combat_text = f"{banner_text} {_entries_text(read_roi('combat_hud'))}"
    if _match_keywords(combat_text, catalog.arena_keywords("combat_active")):
        return ArenaState.COMBAT_ACTIVE, meta
    if _match_keywords(_entries_text(read_roi("world_hud")), catalog.arena_keywords("world_idle")):
        return ArenaState.WORLD_IDLE, meta

    return ArenaState.UNKNOWN, meta


# ---------------------------------------------------------------------------
# L3 BoundedArenaController
# ---------------------------------------------------------------------------


class BoundedArenaController:
    """L3 bounded-arena 3D combat loop orchestrating `maasp.ariadne.SettingsGuard` + `maasp.c3.Actuators3C`.

    Designed for `历练` stamina stages and extensible to future enclosed wave modes
    (such as `希尔伯特旅馆`) via `ArenaExtensionHook`.
    """

    def __init__(
        self,
        controller: Controller | Any,
        *,
        ocr_fn: OcrReader,
        config: CombatConfig = DEFAULT_COMBAT_CONFIG,
        catalog: StaminaStageCatalog | None = None,
        controls_3c: Actuators3C | None = None,
        settings_guard: AbstractContextManager[Any] | None = None,
        camera_controller: CameraServo | None = None,
        extension_hook: ArenaExtensionHook | None = None,
        telemetry: RunTelemetry | None = None,
        stuck_tracker: StuckStateTracker | None = None,
        sleep_fn: Callable[[float], None] = time.sleep,
        clock_fn: Callable[[], float] = time.monotonic,
        cancel_check: Callable[[], bool] | None = None,
    ) -> None:
        self._controller = controller
        self._ocr_fn = ocr_fn
        self._config = config
        self._catalog = catalog or load_stamina_catalog()
        self._bus = InputBus(controller)
        self._c3_layout = load_c3_layout()
        self._controls = controls_3c or Actuators3C(
            self._bus,
            self._c3_layout,
            dry_run=config.dry_run,
        )
        self._settings_guard = settings_guard
        self._camera = camera_controller
        self._hook = extension_hook
        self._telemetry = telemetry or RunTelemetry()
        self._stuck = stuck_tracker or StuckStateTracker(
            warn_threshold=4,
            max_repeats=8,
            max_unknown_retries=10,
        )
        self._sleep = sleep_fn
        self._clock = clock_fn
        self._cancel_check = cancel_check
        self._logs: list[str] = []

    @property
    def config(self) -> CombatConfig:
        return self._config

    @property
    def catalog(self) -> StaminaStageCatalog:
        return self._catalog

    @property
    def controls(self) -> Actuators3C:
        return self._controls

    @property
    def telemetry(self) -> RunTelemetry:
        return self._telemetry

    def _log(self, msg: str) -> None:
        self._logs.append(msg)

    def _is_cancelled(self) -> bool:
        return bool(self._cancel_check is not None and self._cancel_check())

    def _build_settings_guard_context(self) -> tuple[AbstractContextManager[Any], bool]:
        if not self._config.use_settings_guard:
            return nullcontext(), False
        if self._settings_guard is None:
            profile = AutomationSettingsProfile(
                simplified_combat=self._config.simplified_combat,
                minimap_lock_north=self._config.minimap_lock_north,
                restore_on_exit=self._config.restore_settings_on_exit,
            )
            self._settings_guard = SettingsGuard(
                VisionEngine(ocr_reader=self._ocr_fn),
                self._bus,
                profile=profile,
                dry_run=self._config.dry_run,
                sleep_fn=self._sleep,
            )
        return self._settings_guard, True

    def _click(self, point: Point) -> None:
        if not self._config.dry_run:
            self._controller.post_click(int(point[0]), int(point[1])).wait()

    def _press_esc(self) -> None:
        if not self._config.dry_run:
            self._controller.post_click_key(_VK_ESC).wait()

    def _read_live_stamina(self) -> int | None:
        frame = capture_frame(self._controller)
        entries = self._ocr_fn(frame, self._catalog.arena_roi("stamina_counter"))
        parsed = parse_stamina_counter(_entries_text(entries))
        return parsed[0] if parsed is not None else None

    def _build_result(
        self,
        stage: StaminaStageEntry,
        *,
        succeeded: bool,
        stop_reason: CombatStopReason,
        t_start: float,
        runs_completed: int = 0,
        runs_attempted: int = 0,
        defeats: int = 0,
        stamina_initial: int | None = None,
        stamina_remaining: int | None = None,
        settings_guarded: bool = False,
        settings_restored: bool = False,
    ) -> CombatRunResult:
        self._telemetry.mark_finished()
        return CombatRunResult(
            succeeded=succeeded,
            stage_id=stage.id,
            category=stage.category_id,
            runs_completed=runs_completed,
            runs_attempted=runs_attempted,
            defeats=defeats,
            stamina_initial=stamina_initial,
            stamina_remaining=stamina_remaining,
            stamina_spent_estimate=runs_completed * stage.stamina_cost,
            stop_reason=stop_reason,
            settings_guarded=settings_guarded,
            settings_restored=settings_restored,
            elapsed_s=max(0.0, self._clock() - t_start),
            logs=tuple(self._logs),
            telemetry_summary=self._telemetry.to_dict(),
        )

    def _decide_retry_after_victory(
        self,
        *,
        runs_completed: int,
        stamina_remaining: int | None,
        stage: StaminaStageEntry,
    ) -> tuple[bool, CombatStopReason]:
        if self._hook is not None:
            override = self._hook.should_continue_after_victory(
                runs_completed=runs_completed,
                stamina_remaining=stamina_remaining,
                stage=stage,
            )
            if override is not None:
                return override, CombatStopReason.COMPLETED_MAX_RUNS
        if runs_completed >= self._config.max_runs:
            return False, CombatStopReason.COMPLETED_MAX_RUNS
        if stamina_remaining is not None and not can_afford_next_run(
            stamina_remaining,
            stage.stamina_cost,
            self._config.min_stamina_reserve,
        ):
            reason = (
                CombatStopReason.STAMINA_RESERVE_REACHED
                if stamina_remaining >= stage.stamina_cost
                else CombatStopReason.INSUFFICIENT_STAMINA
            )
            return False, reason
        return True, CombatStopReason.COMPLETED_MAX_RUNS

    def _preflight_check(
        self,
        stage: StaminaStageEntry,
        *,
        t_start: float,
        initial_stamina: int | None,
        weekly_attempts_remaining: int | None,
    ) -> tuple[int | None, CombatRunResult | None]:
        """Run 0-stamina opt-in, weekly cap, reserve floor, and dry-run gates."""
        if not self._config.enabled or self._config.max_runs <= 0:
            self._log(
                f"combat_skipped_opt_in_disabled stage={stage.id} enabled={self._config.enabled} "
                f"max_runs={self._config.max_runs}"
            )
            return initial_stamina, self._build_result(
                stage,
                succeeded=True,
                stop_reason=CombatStopReason.OPT_IN_DISABLED,
                t_start=t_start,
                stamina_initial=initial_stamina,
                stamina_remaining=initial_stamina,
            )

        if (
            stage.weekly_reward_limit is not None
            and weekly_attempts_remaining is not None
            and weekly_attempts_remaining <= 0
            and not self._config.allow_weekly_without_rewards
        ):
            self._log(f"weekly_limit_reached stage={stage.id} remaining={weekly_attempts_remaining}")
            return initial_stamina, self._build_result(
                stage,
                succeeded=True,
                stop_reason=CombatStopReason.WEEKLY_LIMIT_REACHED,
                t_start=t_start,
                stamina_initial=initial_stamina,
                stamina_remaining=initial_stamina,
            )

        stamina_initial = initial_stamina if initial_stamina is not None else self._read_live_stamina()
        if stamina_initial is not None and not can_afford_next_run(
            stamina_initial,
            stage.stamina_cost,
            self._config.min_stamina_reserve,
        ):
            stop_reason = (
                CombatStopReason.STAMINA_RESERVE_REACHED
                if stamina_initial >= stage.stamina_cost
                else CombatStopReason.INSUFFICIENT_STAMINA
            )
            self._log(
                f"preflight_stamina_stop stage={stage.id} stamina={stamina_initial} "
                f"cost={stage.stamina_cost} reserve={self._config.min_stamina_reserve}"
            )
            return stamina_initial, self._build_result(
                stage,
                succeeded=True,
                stop_reason=stop_reason,
                t_start=t_start,
                stamina_initial=stamina_initial,
                stamina_remaining=stamina_initial,
            )

        if self._config.dry_run:
            self._log(
                f"dry_run_complete stage={stage.id} max_runs={self._config.max_runs} "
                f"stamina={stamina_initial} reserve={self._config.min_stamina_reserve}"
            )
            return stamina_initial, self._build_result(
                stage,
                succeeded=True,
                stop_reason=CombatStopReason.DRY_RUN_COMPLETE,
                t_start=t_start,
                stamina_initial=stamina_initial,
                stamina_remaining=stamina_initial,
                settings_guarded=self._config.use_settings_guard,
                settings_restored=self._config.use_settings_guard and self._config.restore_settings_on_exit,
            )

        return stamina_initial, None

    def _run_combat_burst(self, *, tick_index: int, full: bool = True) -> None:
        if full and self._hook is not None:
            self._hook.on_combat_tick(tick_index=tick_index, controls=self._controls)
        t_act = time.perf_counter()
        self._controls.combat_burst(
            clicks=self._config.attack_bursts if full else 1,
            click_hold_ms=self._config.attack_hold_ms,
            click_gap_ms=80 if full else 60,
            lock_on=False,
            cast_skill=self._config.include_skill if full else False,
            cast_ult=self._config.include_ultimate if full else False,
            cancel_check=self._is_cancelled,
        )
        if full:
            self._telemetry.record_action((time.perf_counter() - t_act) * 1000.0)

    def run_stage(
        self,
        stage: StaminaStageEntry,
        *,
        initial_stamina: int | None = None,
        weekly_attempts_remaining: int | None = None,
    ) -> CombatRunResult:
        """Execute bounded-arena combat runs for `stage` under strict stamina & safety guardrails."""
        t_start = self._clock()
        self._logs.clear()
        self._telemetry.reset()
        self._stuck.reset()

        stamina_initial, early_result = self._preflight_check(
            stage,
            t_start=t_start,
            initial_stamina=initial_stamina,
            weekly_attempts_remaining=weekly_attempts_remaining,
        )
        if early_result is not None:
            return early_result

        stamina_remaining = stamina_initial
        runs_completed, runs_attempted, defeats = 0, 1, 0
        stop_reason, succeeded = CombatStopReason.COMPLETED_MAX_RUNS, True
        settings_guarded, settings_restored = False, False
        run_started_at = self._clock()
        locked_on, entered_combat = False, False
        combat_tick_index = 0

        guard_ctx, will_guard = self._build_settings_guard_context()
        try:
            with guard_ctx:
                settings_guarded = will_guard
                if self._camera is not None:
                    self._camera.invalidate_background()

                while True:
                    if self._is_cancelled():
                        stop_reason, succeeded = CombatStopReason.CANCELLED, False
                        self._log("combat_cancelled_by_tasker")
                        break

                    if (self._clock() - run_started_at) >= self._config.combat_timeout_s:
                        stop_reason, succeeded = CombatStopReason.TIMEOUT, False
                        self._log(
                            f"combat_timeout stage={stage.id} run={runs_attempted} "
                            f"timeout_s={self._config.combat_timeout_s}"
                        )
                        self._click(self._catalog.arena_click_xy("exit"))
                        break

                    t_cls = time.perf_counter()
                    frame = capture_frame(self._controller)
                    state, meta = classify_arena_state(frame, self._ocr_fn, self._catalog)
                    self._telemetry.record_state_classify(
                        (time.perf_counter() - t_cls) * 1000.0, state=state.value
                    )
                    if "stamina" in meta:
                        stamina_remaining = int(meta["stamina"])

                    stuck_decision = self._stuck.observe(
                        state.value,
                        compute_frame_fingerprint(frame),
                        animating=state in (ArenaState.LOADING, ArenaState.COMBAT_ACTIVE),
                    )
                    if stuck_decision.status == "abort":
                        stop_reason, succeeded = CombatStopReason.STUCK_ABORT, False
                        self._log(f"stuck_abort reason={stuck_decision.reason}")
                        self._click(self._catalog.arena_click_xy("exit"))
                        break
                    if stuck_decision.status == "recover":
                        self._telemetry.record_stuck_recovery()
                        self._log(f"stuck_recover state={state.value} repeats={stuck_decision.repeats}")
                        if state == ArenaState.COMBAT_ACTIVE:
                            self._controls.tap_lock_on()
                            self._controls.move(MoveDirection.FORWARD, 450, sprint=False)
                        else:
                            self._click(self._catalog.arena_click_xy("neutral_dismiss"))

                    if state == ArenaState.REFILL_GUARD:
                        stop_reason, succeeded = CombatStopReason.REFILL_PROMPT_ABORTED, True
                        self._log("refill_guard_triggered: pressing ESC and aborting cleanly")
                        self._press_esc()
                        break
                    if state == ArenaState.LOADING:
                        self._sleep(self._config.state_poll_interval_s)
                        continue
                    if state == ArenaState.INTERACT_START:
                        self._log(f"arena_interact_start run={runs_attempted}")
                        self._controls.tap_interact()
                        self._telemetry.record_action(10.0)
                        self._sleep(self._config.state_poll_interval_s)
                        continue
                    if state == ArenaState.COMBAT_ACTIVE:
                        entered_combat = True
                        if not locked_on:
                            self._controls.tap_lock_on()
                            locked_on = True
                        self._run_combat_burst(tick_index=combat_tick_index, full=True)
                        combat_tick_index += 1
                        continue
                    if state == ArenaState.CLAIM_REWARDS:
                        claim_xy = meta.get("claim_xy", self._catalog.arena_click_xy("claim_rewards"))
                        self._log(f"arena_claim_rewards xy={claim_xy}")
                        self._click(claim_xy)
                        self._telemetry.record_action(15.0)
                        self._sleep(self._config.state_poll_interval_s)
                        continue
                    if state == ArenaState.VICTORY:
                        runs_completed += 1
                        if "stamina" not in meta and stamina_remaining is not None:
                            stamina_remaining = max(0, stamina_remaining - stage.stamina_cost)
                        self._log(
                            f"arena_victory runs_completed={runs_completed}/{self._config.max_runs} "
                            f"stamina_remaining={stamina_remaining}"
                        )
                        should_retry, next_stop_reason = self._decide_retry_after_victory(
                            runs_completed=runs_completed,
                            stamina_remaining=stamina_remaining,
                            stage=stage,
                        )
                        if should_retry:
                            retry_xy = meta.get("retry_xy", self._catalog.arena_click_xy("retry"))
                            self._log(f"arena_retry xy={retry_xy}")
                            self._click(retry_xy)
                            self._telemetry.record_action(15.0)
                            runs_attempted += 1
                            run_started_at = self._clock()
                            locked_on, entered_combat = False, False
                            self._stuck.reset()
                            self._sleep(self._config.state_poll_interval_s)
                            continue
                        exit_xy = meta.get("exit_xy", self._catalog.arena_click_xy("exit"))
                        stop_reason = next_stop_reason
                        self._log(f"arena_exit xy={exit_xy} reason={stop_reason.value}")
                        self._click(exit_xy)
                        self._telemetry.record_action(15.0)
                        break
                    if state == ArenaState.DEFEAT:
                        defeats += 1
                        self._log(f"arena_defeat defeats={defeats}/{self._config.max_defeats}")
                        if defeats >= self._config.max_defeats:
                            self._click(meta.get("exit_xy", self._catalog.arena_click_xy("exit")))
                            stop_reason, succeeded = CombatStopReason.DEFEAT_LIMIT, False
                            break
                        self._click(meta.get("retry_xy", self._catalog.arena_click_xy("retry")))
                        runs_attempted += 1
                        run_started_at = self._clock()
                        locked_on = False
                        self._stuck.reset()
                        self._sleep(self._config.state_poll_interval_s)
                        continue
                    if state == ArenaState.WORLD_IDLE:
                        if runs_completed > 0:
                            stop_reason = CombatStopReason.EXITED_TO_WORLD
                            self._log("arena_exited_to_world_after_victory")
                            break
                        self._log("arena_world_approach: stepping forward toward arena trigger")
                        self._controls.move(MoveDirection.FORWARD, 650, sprint=False)
                        self._controls.tap_interact()
                        self._sleep(self._config.state_poll_interval_s)
                        continue

                    self._telemetry.record_unknown_retry()
                    if entered_combat:
                        self._run_combat_burst(tick_index=combat_tick_index, full=False)
                    self._sleep(self._config.state_poll_interval_s)
        finally:
            if settings_guarded and self._config.restore_settings_on_exit:
                settings_restored = True

        return self._build_result(
            stage,
            succeeded=succeeded,
            stop_reason=stop_reason,
            t_start=t_start,
            runs_completed=runs_completed,
            runs_attempted=runs_attempted,
            defeats=defeats,
            stamina_initial=stamina_initial,
            stamina_remaining=stamina_remaining,
            settings_guarded=settings_guarded,
            settings_restored=settings_restored,
        )
