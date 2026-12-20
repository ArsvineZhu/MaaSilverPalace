from __future__ import annotations

import re
import time
from collections.abc import Callable, Sequence
from contextlib import AbstractContextManager, nullcontext
from typing import Any, Protocol

import cv2
import numpy as np
from maa.controller import Controller

from maasp.game.camera import CameraController
from maasp.game.controls_3c import Controls3C, MoveDirection
from maasp.game.settings_guard import (
    AutomationSettingsProfile,
    OcrEntry,
    OcrReader,
    SettingsGuard,
    normalize_ocr_text,
)
from maasp.platform.controller import capture_frame
from maasp.platform.telemetry import RunTelemetry, StuckStateTracker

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

    def on_combat_tick(self, *, tick_index: int, controls: Controls3C) -> None:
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
    current = int(match.group(1))
    maximum = int(match.group(2))
    if maximum < 60 or maximum > 1000 or current > 9999:
        return None
    return (current, maximum)


def parse_weekly_attempts(text: str) -> tuple[int, int] | None:
    """Parse weekly reward attempts text such as `'本周可收取奖励次数:0/3'` into `(remaining, total)`."""
    match = re.search(r"(\d+)\s*/\s*(\d+)", text)
    if not match:
        return None
    remaining = int(match.group(1))
    total = int(match.group(2))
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
    if not norm:
        return False
    return any(normalize_ocr_text(kw) in norm for kw in keywords if kw)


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

    # Read stamina counter opportunistically when visible in top-right corner
    stamina_entries = read_roi("stamina_counter")
    parsed_stamina = parse_stamina_counter(_entries_text(stamina_entries))
    if parsed_stamina is not None:
        meta["stamina"] = parsed_stamina[0]
        meta["stamina_max"] = parsed_stamina[1]

    # 1. Hard safety priority: Stamina Refill Modal Guard (NEVER confirm!)
    refill_entries = read_roi("refill_modal")
    if _match_keywords(_entries_text(refill_entries), catalog.arena_keywords("refill_guard")):
        return ArenaState.REFILL_GUARD, meta

    # 2. Reward claim prompt & Victory / Defeat settlement overlays
    settlement_entries = read_roi("settlement_actions")
    settlement_text = _entries_text(settlement_entries)
    banner_entries = read_roi("banner")
    banner_text = _entries_text(banner_entries)
    combined_settlement = f"{banner_text} {settlement_text}"

    retry_xy = _find_keyword_center(settlement_entries, catalog.arena_keywords("retry"))
    exit_xy = _find_keyword_center(settlement_entries, catalog.arena_keywords("exit"))
    claim_xy = _find_keyword_center(settlement_entries, catalog.arena_keywords("claim_rewards"))
    if retry_xy is not None:
        meta["retry_xy"] = retry_xy
    if exit_xy is not None:
        meta["exit_xy"] = exit_xy
    if claim_xy is not None:
        meta["claim_xy"] = claim_xy

    if _match_keywords(combined_settlement, catalog.arena_keywords("defeat")):
        return ArenaState.DEFEAT, meta

    if _match_keywords(combined_settlement, catalog.arena_keywords("claim_rewards")):
        return ArenaState.CLAIM_REWARDS, meta

    if _match_keywords(combined_settlement, catalog.arena_keywords("victory")) or (
        retry_xy is not None and exit_xy is not None
    ):
        return ArenaState.VICTORY, meta

    # 3. Loading screen
    loading_entries = read_roi("loading")
    loading_text = _entries_text(loading_entries)
    if _match_keywords(loading_text, catalog.arena_keywords("loading")) or _PROGRESS_PCT_RE.search(
        loading_text
    ):
        return ArenaState.LOADING, meta

    # 4. In-arena interact prompt to trigger wave/trial start ([F] 开启历练)
    interact_entries = read_roi("interact_prompt")
    if _match_keywords(_entries_text(interact_entries), catalog.arena_keywords("interact_start")):
        return ArenaState.INTERACT_START, meta

    # 5. Active combat HUD vs Main World idle HUD
    combat_entries = read_roi("combat_hud")
    if _match_keywords(
        f"{banner_text} {_entries_text(combat_entries)}", catalog.arena_keywords("combat_active")
    ):
        return ArenaState.COMBAT_ACTIVE, meta

    world_entries = read_roi("world_hud")
    if _match_keywords(_entries_text(world_entries), catalog.arena_keywords("world_idle")):
        return ArenaState.WORLD_IDLE, meta

    return ArenaState.UNKNOWN, meta


# ---------------------------------------------------------------------------
# Layer 2 BoundedArenaController
# ---------------------------------------------------------------------------


DEFAULT_COMBAT_CONFIG = CombatConfig()


class BoundedArenaController:
    """Layer 2 bounded-arena 3D combat loop orchestrating Layer 1 `SettingsGuard` + `Controls3C`.

    Designed for `历练` stamina stages and extensible to future enclosed wave modes
    (such as `希尔伯特旅馆`) via `ArenaExtensionHook`.
    """

    def __init__(
        self,
        controller: Controller,
        *,
        ocr_fn: OcrReader,
        config: CombatConfig = DEFAULT_COMBAT_CONFIG,
        catalog: StaminaStageCatalog | None = None,
        controls_3c: Controls3C | None = None,
        settings_guard: SettingsGuard | None = None,
        camera_controller: CameraController | None = None,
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
        self._controls = controls_3c or Controls3C(
            controller,
            dry_run=config.dry_run,
            sleep_fn=sleep_fn,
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
    def controls(self) -> Controls3C:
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
        guard = self._settings_guard
        if guard is None:
            profile = AutomationSettingsProfile(
                simplified_combat=self._config.simplified_combat,
                minimap_lock_north=self._config.minimap_lock_north,
                restore_on_exit=self._config.restore_settings_on_exit,
            )
            guard = SettingsGuard(
                self._controller,
                ocr_fn=self._ocr_fn,
                profile=profile,
                dry_run=self._config.dry_run,
                sleep_fn=self._sleep,
            )
            self._settings_guard = guard
        return guard, True

    def _click(self, point: Point) -> None:
        if self._config.dry_run:
            return
        self._controller.post_click(int(point[0]), int(point[1])).wait()

    def _press_esc(self) -> None:
        if self._config.dry_run:
            return
        self._controller.post_click_key(_VK_ESC).wait()

    def _read_live_stamina(self) -> int | None:
        frame = capture_frame(self._controller)
        entries = self._ocr_fn(frame, self._catalog.arena_roi("stamina_counter"))
        parsed = parse_stamina_counter(_entries_text(entries))
        return parsed[0] if parsed is not None else None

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

        # 1. Hard 0-Stamina opt-in guardrail
        if not self._config.enabled or self._config.max_runs <= 0:
            self._log(
                f"combat_skipped_opt_in_disabled stage={stage.id} enabled={self._config.enabled} "
                f"max_runs={self._config.max_runs}"
            )
            self._telemetry.mark_finished()
            return CombatRunResult(
                succeeded=True,
                stage_id=stage.id,
                category=stage.category_id,
                runs_completed=0,
                runs_attempted=0,
                defeats=0,
                stamina_initial=initial_stamina,
                stamina_remaining=initial_stamina,
                stamina_spent_estimate=0,
                stop_reason=CombatStopReason.OPT_IN_DISABLED,
                settings_guarded=False,
                settings_restored=False,
                elapsed_s=max(0.0, self._clock() - t_start),
                logs=tuple(self._logs),
                telemetry_summary=self._telemetry.to_dict(),
            )

        # 2. Weekly boss remaining attempts guardrail
        if (
            stage.weekly_reward_limit is not None
            and weekly_attempts_remaining is not None
            and weekly_attempts_remaining <= 0
            and not self._config.allow_weekly_without_rewards
        ):
            self._log(f"weekly_limit_reached stage={stage.id} remaining={weekly_attempts_remaining}")
            self._telemetry.mark_finished()
            return CombatRunResult(
                succeeded=True,
                stage_id=stage.id,
                category=stage.category_id,
                runs_completed=0,
                runs_attempted=0,
                defeats=0,
                stamina_initial=initial_stamina,
                stamina_remaining=initial_stamina,
                stamina_spent_estimate=0,
                stop_reason=CombatStopReason.WEEKLY_LIMIT_REACHED,
                settings_guarded=False,
                settings_restored=False,
                elapsed_s=max(0.0, self._clock() - t_start),
                logs=tuple(self._logs),
                telemetry_summary=self._telemetry.to_dict(),
            )

        # 3. Pre-flight stamina & reserve floor check
        stamina_initial = initial_stamina if initial_stamina is not None else self._read_live_stamina()
        stamina_remaining = stamina_initial
        if stamina_remaining is not None and not can_afford_next_run(
            stamina_remaining,
            stage.stamina_cost,
            self._config.min_stamina_reserve,
        ):
            stop_reason = (
                CombatStopReason.STAMINA_RESERVE_REACHED
                if stamina_remaining >= stage.stamina_cost
                else CombatStopReason.INSUFFICIENT_STAMINA
            )
            self._log(
                f"preflight_stamina_stop stage={stage.id} stamina={stamina_remaining} "
                f"cost={stage.stamina_cost} reserve={self._config.min_stamina_reserve}"
            )
            self._telemetry.mark_finished()
            return CombatRunResult(
                succeeded=True,
                stage_id=stage.id,
                category=stage.category_id,
                runs_completed=0,
                runs_attempted=0,
                defeats=0,
                stamina_initial=stamina_initial,
                stamina_remaining=stamina_remaining,
                stamina_spent_estimate=0,
                stop_reason=stop_reason,
                settings_guarded=False,
                settings_restored=False,
                elapsed_s=max(0.0, self._clock() - t_start),
                logs=tuple(self._logs),
                telemetry_summary=self._telemetry.to_dict(),
            )

        # 4. Dry-run short circuit (validates settings guard & plan with 0 live clicks)
        if self._config.dry_run:
            self._log(
                f"dry_run_complete stage={stage.id} max_runs={self._config.max_runs} "
                f"stamina={stamina_remaining} reserve={self._config.min_stamina_reserve}"
            )
            self._telemetry.mark_finished()
            return CombatRunResult(
                succeeded=True,
                stage_id=stage.id,
                category=stage.category_id,
                runs_completed=0,
                runs_attempted=0,
                defeats=0,
                stamina_initial=stamina_initial,
                stamina_remaining=stamina_remaining,
                stamina_spent_estimate=0,
                stop_reason=CombatStopReason.DRY_RUN_COMPLETE,
                settings_guarded=self._config.use_settings_guard,
                settings_restored=self._config.use_settings_guard and self._config.restore_settings_on_exit,
                elapsed_s=max(0.0, self._clock() - t_start),
                logs=tuple(self._logs),
                telemetry_summary=self._telemetry.to_dict(),
            )

        runs_completed = 0
        runs_attempted = 1
        defeats = 0
        stop_reason = CombatStopReason.COMPLETED_MAX_RUNS
        succeeded = True
        settings_guarded = False
        settings_restored = False
        run_started_at = self._clock()
        locked_on_current_run = False
        combat_tick_index = 0
        entered_combat_this_run = False

        guard_ctx, will_guard = self._build_settings_guard_context()
        try:
            with guard_ctx:
                settings_guarded = will_guard
                if self._camera is not None:
                    self._camera.invalidate_background()

                while True:
                    if self._is_cancelled():
                        stop_reason = CombatStopReason.CANCELLED
                        succeeded = False
                        self._log("combat_cancelled_by_tasker")
                        break

                    if (self._clock() - run_started_at) >= self._config.combat_timeout_s:
                        stop_reason = CombatStopReason.TIMEOUT
                        succeeded = False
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

                    # Check bounded stuck detector
                    fp = compute_frame_fingerprint(frame)
                    stuck_decision = self._stuck.observe(
                        state.value,
                        fp,
                        animating=state in (ArenaState.LOADING, ArenaState.COMBAT_ACTIVE),
                    )
                    if stuck_decision.status == "abort":
                        stop_reason = CombatStopReason.STUCK_ABORT
                        succeeded = False
                        self._log(f"stuck_abort reason={stuck_decision.reason}")
                        self._click(self._catalog.arena_click_xy("exit"))
                        break
                    if stuck_decision.status == "recover":
                        self._telemetry.record_stuck_recovery()
                        self._log(f"stuck_recover state={state.value} repeats={stuck_decision.repeats}")
                        if state == ArenaState.COMBAT_ACTIVE:
                            self._controls.lock_on()
                            self._controls.move(MoveDirection.FORWARD, 450, sprint=False)
                        else:
                            self._click(self._catalog.arena_click_xy("neutral_dismiss"))

                    # State dispatch
                    if state == ArenaState.REFILL_GUARD:
                        stop_reason = CombatStopReason.REFILL_PROMPT_ABORTED
                        succeeded = True
                        self._log("refill_guard_triggered: pressing ESC and aborting cleanly")
                        self._press_esc()
                        break

                    if state == ArenaState.LOADING:
                        self._sleep(self._config.state_poll_interval_s)
                        continue

                    if state == ArenaState.INTERACT_START:
                        self._log(f"arena_interact_start run={runs_attempted}")
                        self._controls.interact()
                        self._telemetry.record_action(10.0)
                        self._sleep(self._config.state_poll_interval_s)
                        continue

                    if state == ArenaState.COMBAT_ACTIVE:
                        entered_combat_this_run = True
                        if not locked_on_current_run:
                            self._controls.lock_on()
                            locked_on_current_run = True
                        if self._hook is not None:
                            self._hook.on_combat_tick(tick_index=combat_tick_index, controls=self._controls)
                        combat_tick_index += 1
                        t_act = time.perf_counter()
                        self._controls.simplified_combat_cycle(
                            cycles=1,
                            attack_hold_ms=self._config.attack_hold_ms,
                            attack_bursts=self._config.attack_bursts,
                            interval_ms=80,
                            include_skill=self._config.include_skill,
                            include_ultimate=self._config.include_ultimate,
                            stop_check=self._is_cancelled,
                        )
                        self._telemetry.record_action((time.perf_counter() - t_act) * 1000.0)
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
                            locked_on_current_run = False
                            entered_combat_this_run = False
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
                            exit_xy = meta.get("exit_xy", self._catalog.arena_click_xy("exit"))
                            self._click(exit_xy)
                            stop_reason = CombatStopReason.DEFEAT_LIMIT
                            succeeded = False
                            break
                        retry_xy = meta.get("retry_xy", self._catalog.arena_click_xy("retry"))
                        self._click(retry_xy)
                        runs_attempted += 1
                        run_started_at = self._clock()
                        locked_on_current_run = False
                        self._stuck.reset()
                        self._sleep(self._config.state_poll_interval_s)
                        continue

                    if state == ArenaState.WORLD_IDLE:
                        if runs_completed > 0:
                            stop_reason = CombatStopReason.EXITED_TO_WORLD
                            self._log("arena_exited_to_world_after_victory")
                            break
                        # Just teleported into world arena outskirts: step forward toward start trigger
                        self._log("arena_world_approach: stepping forward toward arena trigger")
                        self._controls.move(MoveDirection.FORWARD, 650, sprint=False)
                        self._controls.interact()
                        self._sleep(self._config.state_poll_interval_s)
                        continue

                    # UNKNOWN frame
                    self._telemetry.record_unknown_retry()
                    if entered_combat_this_run:
                        # During intense VFX frames combat HUD OCR can momentarily miss: keep light pressure
                        self._controls.simplified_combat_cycle(
                            cycles=1,
                            attack_hold_ms=self._config.attack_hold_ms,
                            attack_bursts=1,
                            interval_ms=60,
                            include_skill=False,
                            include_ultimate=False,
                            stop_check=self._is_cancelled,
                        )
                    self._sleep(self._config.state_poll_interval_s)
        finally:
            if settings_guarded and self._config.restore_settings_on_exit:
                settings_restored = True
            self._telemetry.mark_finished()

        stamina_spent = runs_completed * stage.stamina_cost
        return CombatRunResult(
            succeeded=succeeded,
            stage_id=stage.id,
            category=stage.category_id,
            runs_completed=runs_completed,
            runs_attempted=runs_attempted,
            defeats=defeats,
            stamina_initial=stamina_initial,
            stamina_remaining=stamina_remaining,
            stamina_spent_estimate=stamina_spent,
            stop_reason=stop_reason,
            settings_guarded=settings_guarded,
            settings_restored=settings_restored,
            elapsed_s=max(0.0, self._clock() - t_start),
            logs=tuple(self._logs),
            telemetry_summary=self._telemetry.to_dict(),
        )
