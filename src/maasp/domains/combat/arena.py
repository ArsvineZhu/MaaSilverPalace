from __future__ import annotations

import time
from collections.abc import Callable
from contextlib import AbstractContextManager, nullcontext
from typing import Any, Protocol

import numpy as np
from maa.controller import Controller

from maasp.ariadne import AutomationSettingsProfile, SettingsGuard
from maasp.c3 import (
    Actuators3C,
    CameraServo,
    CombatKernel,
    CombatKernelConfig,
    MarkerSensor,
    MinimapRadarSensor,
    MoveDirection,
    load_c3_layout,
)
from maasp.platform import InputBus, OcrReader
from maasp.platform.controller import capture_frame
from maasp.platform.telemetry import RunTelemetry, StuckStateTracker
from maasp.vision import VisionEngine

from .catalog import StaminaStageCatalog, load_stamina_catalog
from .classifier import (
    can_afford_next_run,
    classify_active_combat_fast,
    classify_arena_state,
    compute_frame_fingerprint,
    entries_text,
    parse_stamina_counter,
    parse_weekly_attempts,
)
from .homing import home_to_reward_beacon
from .models import (
    ArenaState,
    CombatConfig,
    CombatRunResult,
    CombatStopReason,
    Point,
    StaminaStageEntry,
)

_VK_ESC = 0x1B

DEFAULT_COMBAT_CONFIG = CombatConfig()

__all__ = [
    "ArenaExtensionHook",
    "BoundedArenaController",
    "can_afford_next_run",
    "classify_active_combat_fast",
    "classify_arena_state",
    "compute_frame_fingerprint",
    "parse_stamina_counter",
    "parse_weekly_attempts",
]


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
        parsed = parse_stamina_counter(entries_text(entries))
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
        stamina_spent_override: int | None = None,
    ) -> CombatRunResult:
        self._telemetry.mark_finished()
        spent = (
            stamina_spent_override
            if stamina_spent_override is not None
            else runs_completed * stage.stamina_cost
        )
        return CombatRunResult(
            succeeded=succeeded,
            stage_id=stage.id,
            category=stage.category_id,
            runs_completed=runs_completed,
            runs_attempted=runs_attempted,
            defeats=defeats,
            stamina_initial=stamina_initial,
            stamina_remaining=stamina_remaining,
            stamina_spent_estimate=spent,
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

    def _run_combat_session(
        self,
        *,
        run_started_at: float,
        radar_sensor: MinimapRadarSensor,
    ) -> tuple[ArenaState, dict[str, Any], int, np.ndarray | None]:
        """Delegate active fighting to L1 zero-OCR ``CombatKernel`` (~20-30 Hz QTE/radar loop)."""
        remaining_s = max(1.0, self._config.combat_timeout_s - (self._clock() - run_started_at))
        kernel = CombatKernel(
            self._controller,
            self._controls,
            self._c3_layout,
            radar_sensor=radar_sensor,
            sleep_fn=self._sleep,
            clock_fn=self._clock,
        )
        kcfg = CombatKernelConfig(
            max_duration_s=remaining_s,
            attack_hold_ms=self._config.attack_hold_ms,
            main_dps_slot=self._config.main_dps_slot,
            include_skill=self._config.include_skill,
            include_ultimate=self._config.include_ultimate,
        )

        def _check_exit(cf: np.ndarray) -> tuple[ArenaState, dict[str, Any]] | None:
            st, meta = classify_active_combat_fast(cf, self._ocr_fn, self._catalog)
            if st is ArenaState.COMBAT_ACTIVE:
                return None
            return (st, meta)

        def _on_tick(tick_idx: int, controls: Actuators3C) -> None:
            if self._hook is not None:
                self._hook.on_combat_tick(tick_index=tick_idx, controls=controls)

        kres = kernel.run(
            kcfg,
            check_exit=_check_exit,
            on_tick=_on_tick if self._hook is not None else None,
            cancel_check=self._is_cancelled,
        )
        self._log(
            f"combat_kernel_done stop={kres.stop_reason} ticks={kres.ticks} "
            f"parries={kres.parries} dodges={kres.dodges} pre_alerts={kres.pre_alerts} "
            f"gap_closes={kres.gap_closes} elapsed_s={kres.elapsed_s:.2f}"
        )
        if kres.ticks > 0:
            self._telemetry.record_action((kres.elapsed_s * 1000.0) / float(kres.ticks))
        if kres.stop_reason == "cancelled":
            return ArenaState.UNKNOWN, {"_kernel_stop": "cancelled"}, kres.ticks, kres.last_frame
        if kres.stop_reason == "timeout":
            return ArenaState.UNKNOWN, {"_kernel_stop": "timeout"}, kres.ticks, kres.last_frame
        assert kres.exit_value is not None
        return kres.exit_value[0], kres.exit_value[1], kres.ticks, kres.last_frame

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
        runs_completed, runs_attempted, defeats, total_spent = 0, 1, 0, 0
        last_claim_mult = 1
        stop_reason, succeeded = CombatStopReason.COMPLETED_MAX_RUNS, True
        settings_guarded, settings_restored = False, False
        run_started_at = self._clock()
        entered_combat = False
        combat_tick_index = 0
        homing_attempts = 0
        vision = VisionEngine(ocr_reader=self._ocr_fn)
        marker_sensor = MarkerSensor(self._c3_layout)
        radar_sensor = MinimapRadarSensor(self._c3_layout)
        pending_state: tuple[ArenaState, dict[str, Any], np.ndarray | None] | None = None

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

                    if pending_state is not None:
                        state, meta, pf = pending_state
                        pending_state = None
                        frame = pf if pf is not None else capture_frame(self._controller)
                    else:
                        t_cls = time.perf_counter()
                        frame = capture_frame(self._controller)
                        if entered_combat:
                            state, meta = classify_active_combat_fast(frame, self._ocr_fn, self._catalog)
                        else:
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
                    if state == ArenaState.TIER_SELECT:
                        enter_xy = meta.get("enter_trial_xy", self._catalog.ui_click_xy("weekly_enter_trial"))
                        self._log(f"arena_tier_select click={enter_xy} run={runs_attempted}")
                        self._click(enter_xy)
                        self._telemetry.record_action(15.0)
                        self._sleep(2.5)
                        continue
                    if state in (ArenaState.INTERACT_START, ArenaState.REWARD_BEACON_INTERACT):
                        self._log(f"arena_interact state={state.value} run={runs_attempted}")
                        self._controls.tap_interact()
                        self._telemetry.record_action(10.0)
                        self._sleep(1.8)
                        continue
                    if state == ArenaState.COMBAT_ACTIVE:
                        entered_combat = True
                        next_state, next_meta, kticks, last_f = self._run_combat_session(
                            run_started_at=run_started_at,
                            radar_sensor=radar_sensor,
                        )
                        combat_tick_index += kticks
                        kstop = next_meta.get("_kernel_stop")
                        if kstop == "cancelled":
                            stop_reason, succeeded = CombatStopReason.CANCELLED, False
                            self._log("combat_cancelled_by_tasker")
                            break
                        if kstop == "timeout":
                            stop_reason, succeeded = CombatStopReason.TIMEOUT, False
                            self._log(
                                f"combat_timeout stage={stage.id} run={runs_attempted} "
                                f"timeout_s={self._config.combat_timeout_s}"
                            )
                            self._click(self._catalog.arena_click_xy("exit"))
                            break
                        if next_state is not ArenaState.UNKNOWN:
                            pending_state = (next_state, next_meta, last_f)
                        continue
                    if state == ArenaState.CLAIM_REWARDS:
                        if not self._config.claim_rewards:
                            abandon_xy = self._catalog.arena_click_xy("claim_abandon")
                            self._log(f"arena_abandon_rewards xy={abandon_xy} (0-stamina mode)")
                            self._click(abandon_xy)
                            runs_completed += 1
                            stop_reason = CombatStopReason.COMPLETED_MAX_RUNS
                            self._sleep(1.2)
                            break
                        eff_mult = 1
                        if self._config.reward_multiplier == 2 and (
                            stamina_remaining is None
                            or can_afford_next_run(
                                stamina_remaining, stage.stamina_cost * 2, self._config.min_stamina_reserve
                            )
                        ):
                            eff_mult = 2
                            radio_xy = self._catalog.arena_click_xy("claim_2x_radio")
                            self._log(f"arena_select_2x_radio xy={radio_xy}")
                            self._click(radio_xy)
                            self._sleep(0.35)
                        last_claim_mult = eff_mult
                        claim_xy = meta.get("claim_xy", self._catalog.arena_click_xy("claim_rewards"))
                        self._log(f"arena_claim_rewards xy={claim_xy} mult={eff_mult}")
                        self._click(claim_xy)
                        self._telemetry.record_action(15.0)
                        self._sleep(2.0)
                        continue
                    if state == ArenaState.VICTORY:
                        runs_completed += 1
                        cost = stage.stamina_cost * last_claim_mult
                        total_spent += cost
                        if "stamina" not in meta and stamina_remaining is not None:
                            stamina_remaining = max(0, stamina_remaining - cost)
                        self._log(
                            f"arena_victory runs_completed={runs_completed}/{self._config.max_runs} "
                            f"stamina_remaining={stamina_remaining} spent_run={cost}"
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
                            entered_combat = False
                            combat_tick_index = 0
                            homing_attempts = 0
                            self._stuck.reset()
                            self._sleep(1.5)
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
                        self._stuck.reset()
                        self._sleep(self._config.state_poll_interval_s)
                        continue
                    if state == ArenaState.WORLD_IDLE:
                        if runs_completed > 0 and not entered_combat:
                            stop_reason = CombatStopReason.EXITED_TO_WORLD
                            self._log("arena_exited_to_world_after_victory")
                            break
                        if entered_combat:
                            if not self._config.claim_rewards:
                                runs_completed += 1
                                stop_reason = CombatStopReason.COMPLETED_MAX_RUNS
                                self._log("arena_practice_clear_skip_claim (0-stamina mode)")
                                break
                            self._log("arena_post_combat_homing_to_reward_beacon")
                            homed = home_to_reward_beacon(
                                self._controller,
                                self._controls,
                                vision,
                                marker_sensor,
                                self._catalog,
                                ocr_fn=self._ocr_fn,
                                camera_servo=self._camera,
                                cancel_check=self._is_cancelled,
                                sleep_fn=self._sleep,
                            )
                            if homed:
                                entered_combat = False
                                homing_attempts = 0
                                self._sleep(0.8)
                                continue
                            homing_attempts += 1
                            self._log(f"arena_homing_retry attempt={homing_attempts}/3")
                            if homing_attempts >= 3:
                                stop_reason, succeeded = CombatStopReason.STUCK_ABORT, False
                                self._log("arena_homing_exhausted_abort")
                                break
                            self._sleep(0.5)
                            continue
                        self._log("arena_world_approach: stepping forward toward hourglass trigger")
                        self._controls.move(MoveDirection.FORWARD, 750, sprint=False)
                        self._sleep(1.0)
                        continue

                    self._telemetry.record_unknown_retry()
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
            stamina_spent_override=total_spent if self._config.claim_rewards else 0,
        )
