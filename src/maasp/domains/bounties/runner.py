"""L3 `悬赏缉录` (Bounties) state machine reusing shared L1 3C & L2 SettingsGuard."""

from __future__ import annotations

import sys
import time
from collections.abc import Callable
from contextlib import AbstractContextManager, ExitStack, nullcontext
from typing import Any

import cv2
import numpy as np
from maa.controller import Controller

from maasp.ariadne import AutomationSettingsProfile, SettingsGuard
from maasp.c3 import (
    Actuators3C,
    MoveDirection,
    WorldHudSensor,
    compute_adaptive_step_ms,
    load_c3_layout,
    sense_marker_approach,
    sense_minimap_threat,
)
from maasp.platform import InputBus, OcrEntry, OcrReader, load_registry, normalize_ocr_text
from maasp.platform.controller import capture_frame
from maasp.platform.telemetry import RunTelemetry, StuckStateTracker
from maasp.vision import VisionEngine

from .catalog import BountyLayout, load_bounty_layout
from .models import BountyConfig, BountyRunResult, BountyScope, BountyState, BountyStopReason

_VK_ESC = 0x1B
_VK_SPACE = 0x20


def _entries_text(entries: list[OcrEntry]) -> str:
    return " ".join(text for _, text in entries)


def _match_kw(text: str, keywords: tuple[str, ...]) -> bool:
    norm = normalize_ocr_text(text)
    return bool(norm) and any(normalize_ocr_text(kw) in norm for kw in keywords if kw)


def _fingerprint(frame_bgr: np.ndarray) -> bytes:
    small = cv2.resize(frame_bgr, (32, 18), interpolation=cv2.INTER_AREA)
    gray = cv2.cvtColor(small, cv2.COLOR_BGR2GRAY) if small.ndim == 3 else small
    return bytes((gray // 16).astype(np.uint8).tobytes())


def classify_bounty_state(
    frame_bgr: np.ndarray,
    ocr_fn: OcrReader,
    layout: BountyLayout,
) -> BountyState:
    """Classify the current Bounties UI or 3D world frame from externalized ROIs."""
    banner = _entries_text(ocr_fn(frame_bgr, layout.roi("banner")))
    actions = _entries_text(ocr_fn(frame_bgr, layout.roi("settlement_actions")))
    combined = f"{banner} {actions}"
    if _match_kw(combined, layout.keywords("bounty_complete")):
        return BountyState.BOUNTY_COMPLETE
    if _match_kw(combined, layout.keywords("challenge_success")):
        return BountyState.CHALLENGE_SUCCESS

    loading = _entries_text(ocr_fn(frame_bgr, layout.roi("loading")))
    if _match_kw(loading, layout.keywords("loading")):
        return BountyState.LOADING

    panel = _entries_text(ocr_fn(frame_bgr, layout.roi("target_panel_action")))
    if _match_kw(panel, layout.keywords("map_fast_travel")):
        return BountyState.MAP_FAST_TRAVEL
    if _match_kw(panel, layout.keywords("panel_track")):
        return BountyState.TARGET_PANEL

    detail_hdr = _entries_text(ocr_fn(frame_bgr, layout.roi("detail_header")))
    detail_rail = _entries_text(ocr_fn(frame_bgr, layout.roi("detail_left_rail")))
    if _match_kw(f"{detail_hdr} {detail_rail}", layout.keywords("detail_page")):
        return BountyState.BOUNTY_DETAIL

    records = _entries_text(ocr_fn(frame_bgr, layout.roi("records_center")))
    if _match_kw(records, layout.keywords("records_page")):
        return BountyState.BOUNTY_RECORDS

    board = _entries_text(ocr_fn(frame_bgr, layout.roi("board_action")))
    if _match_kw(board, layout.keywords("board_accept")) or _match_kw(board, layout.keywords("board_view")):
        return BountyState.BOUNTY_BOARD

    obj = _entries_text(ocr_fn(frame_bgr, layout.roi("combat_objective")))
    if _match_kw(obj, layout.keywords("combat_active")):
        return BountyState.COMBAT_ACTIVE

    world = _entries_text(ocr_fn(frame_bgr, layout.roi("world_hud")))
    if _match_kw(world, layout.keywords("world_idle")):
        return BountyState.WORLD_APPROACH

    dlg = _entries_text(ocr_fn(frame_bgr, layout.roi("dialogue_area")))
    if dlg.strip():
        return BountyState.DIALOGUE

    return BountyState.UNKNOWN


class BountyRunner:
    """Orchestrates zero-stamina `悬赏缉录` runs (sub-nodes -> Big Bounty -> rewards)."""

    def __init__(
        self,
        controller: Controller | Any,
        *,
        ocr_fn: OcrReader,
        config: BountyConfig | None = None,
        layout: BountyLayout | None = None,
        controls_3c: Actuators3C | None = None,
        settings_guard: AbstractContextManager[Any] | None = None,
        telemetry: RunTelemetry | None = None,
        stuck_tracker: StuckStateTracker | None = None,
        sleep_fn: Callable[[float], None] = time.sleep,
        clock_fn: Callable[[], float] = time.monotonic,
        cancel_check: Callable[[], bool] | None = None,
    ) -> None:
        self._controller = controller
        self._ocr_fn = ocr_fn
        self._config = config or BountyConfig()
        self._layout = layout or load_bounty_layout()
        self._bus = InputBus(controller)
        self._c3_layout = load_c3_layout()
        self._controls = controls_3c or Actuators3C(
            self._bus,
            self._c3_layout,
            dry_run=self._config.dry_run,
        )
        self._settings_guard = settings_guard
        self._telemetry = telemetry or RunTelemetry()
        self._stuck = stuck_tracker or StuckStateTracker(
            warn_threshold=5,
            max_repeats=12,
            max_unknown_retries=12,
        )
        self._sleep = sleep_fn
        self._clock = clock_fn
        self._cancel_check = cancel_check
        self._logs: list[str] = []

    def _log(self, msg: str) -> None:
        self._logs.append(msg)

    def _is_cancelled(self) -> bool:
        return bool(self._cancel_check is not None and self._cancel_check())

    def _click(self, point: tuple[int, int]) -> None:
        if not self._config.dry_run:
            self._controller.post_click(int(point[0]), int(point[1])).wait()

    def _press_key(self, vk: int) -> None:
        if not self._config.dry_run:
            self._controller.post_click_key(int(vk)).wait()

    def _guard_context(self) -> AbstractContextManager[Any]:
        if not self._config.use_settings_guard:
            return nullcontext()
        if self._settings_guard is None:
            profile = AutomationSettingsProfile(
                simplified_combat=True,
                minimap_lock_north=True,
                restore_on_exit=self._config.restore_settings_on_exit,
            )
            self._settings_guard = SettingsGuard(
                VisionEngine(ocr_reader=self._ocr_fn),
                self._bus,
                profile=profile,
                dry_run=self._config.dry_run,
                sleep_fn=self._sleep,
            )
        return self._settings_guard

    def _open_bounty_records(self) -> None:
        self._log("bounty_open_esc_p2_records")
        self._press_key(_VK_ESC)
        self._sleep(1.0)
        self._click(self._layout.click_xy("esc_next_page"))
        self._sleep(0.8)
        self._click(self._layout.click_xy("esc_bounties_tile"))
        self._sleep(1.3)

    def _build_result(
        self,
        *,
        succeeded: bool,
        small_completed: int,
        big_completed: int,
        stop_reason: BountyStopReason,
        t_start: float,
    ) -> BountyRunResult:
        self._telemetry.mark_finished()
        return BountyRunResult(
            succeeded=succeeded,
            small_completed=small_completed,
            big_completed=big_completed,
            stop_reason=stop_reason,
            elapsed_s=max(0.0, self._clock() - t_start),
            logs=tuple(self._logs),
            telemetry_summary=self._telemetry.to_dict(),
        )

    def _step_world_approach(
        self,
        frame: np.ndarray,
        vision: VisionEngine,
        tpl: np.ndarray | None,
        min_conf: float,
        prev_dist_m: float | None,
        est_mps: float,
    ) -> tuple[float | None, float]:
        prompt_text = _entries_text(self._ocr_fn(frame, self._layout.roi("interact_prompt")))
        if _match_kw(prompt_text, self._layout.keywords("interact_talk")):
            self._log(f"bounty_interact_prompt text={prompt_text!r}")
            with self._controls.foreground_lease() as lease:
                if lease is not None:
                    lease.key_tap(self._controls.keymap.interact, hold_ms=80)
                else:
                    self._controls.tap_interact()
            self._sleep(1.2)
            return None, est_mps

        if tpl is None:
            self._controls.move(MoveDirection.FORWARD, 320, sprint=False, cancel_check=self._is_cancelled)
            return prev_dist_m, est_mps

        reading = sense_marker_approach(
            frame,
            tpl,
            self._c3_layout,
            vision,
            self._ocr_fn,
            min_confidence=min_conf,
        )
        with self._controls.foreground_lease() as lease:
            km = self._controls.keymap

            def _move(direction: MoveDirection, ms: int) -> None:
                if lease is not None:
                    vk = {
                        MoveDirection.FORWARD: km.forward,
                        MoveDirection.BACKWARD: km.backward,
                        MoveDirection.LEFT: km.left,
                        MoveDirection.RIGHT: km.right,
                    }.get(direction)
                    if vk is not None:
                        lease.key_tap(vk, hold_ms=ms)
                        return
                self._controls.move(direction, ms, sprint=False, cancel_check=self._is_cancelled)

            if not reading.found:
                _move(MoveDirection.FORWARD, 280)
                return None, est_mps
            if not reading.in_front or (
                prev_dist_m is not None
                and reading.distance_m is not None
                and reading.distance_m > prev_dist_m + 1.0
            ):
                _move(MoveDirection.BACKWARD, 420)
                return None, est_mps
            bx, _ = reading.center
            if bx < 520:
                _move(MoveDirection.LEFT, 260)
                return prev_dist_m, est_mps
            if bx > 760:
                _move(MoveDirection.RIGHT, 260)
                return prev_dist_m, est_mps
            hold_ms = compute_adaptive_step_ms(reading.distance_m, est_mps)
            _move(MoveDirection.FORWARD, hold_ms)
            if reading.distance_m is not None:
                return reading.distance_m, est_mps
        return prev_dist_m, est_mps

    def _step_combat(self, frame: np.ndarray, hud: WorldHudSensor, tick: int) -> None:
        parry, dodge = hud.sense_combat_cue(frame, self._ocr_fn)
        threat = sense_minimap_threat(frame, self._c3_layout)
        if parry:
            self._log(f"bounty_cue_parry tick={tick}")
            ok = self._controls.tap_parry(hold_ms=65)
        elif dodge:
            self._log(f"bounty_cue_dodge tick={tick}")
            ok = self._controls.tap_dodge(hold_ms=65)
        else:
            if 1 <= self._config.main_dps_slot <= 4 and (tick == 0 or tick % 12 == 0):
                self._controls.switch_party(self._config.main_dps_slot)
            ok = self._controls.combat_burst(
                clicks=1,
                click_hold_ms=self._config.attack_hold_ms,
                click_gap_ms=40,
                lock_on=False,
                parry=False,
                dodge=False,
                cast_skill=(tick % 5 == 4),
                cast_ult=(tick % 7 == 6),
                cancel_check=self._is_cancelled,
            )
        if not ok and not self._is_cancelled():
            print(f"[maasp] WARNING: bounty_input_failed tick={tick}", file=sys.stderr, flush=True)
        if (
            not parry
            and not dodge
            and threat.enemy_detected
            and (threat.enemy_dx_px**2 + threat.enemy_dy_px**2) > 22.0**2
            and tick > 0
            and tick % 8 == 0
        ):
            self._controls.tap_lock_on()
            self._controls.move(MoveDirection.FORWARD, 220, sprint=False, cancel_check=self._is_cancelled)

    def run(self) -> BountyRunResult:
        """Execute zero-stamina Bounties up to `max_bounties` (or `max_small` in small-only mode)."""
        t_start = self._clock()
        self._logs.clear()
        self._telemetry.reset()
        self._stuck.reset()

        if self._config.dry_run:
            self._log(
                f"dry_run_complete scope={self._config.scope.value} "
                f"max_bounties={self._config.max_bounties} max_small={self._config.max_small}"
            )
            return self._build_result(
                succeeded=True,
                small_completed=0,
                big_completed=0,
                stop_reason=BountyStopReason.DRY_RUN_COMPLETE,
                t_start=t_start,
            )

        reg = load_registry()
        min_conf = reg.camera.marker_min_confidence
        tpl = cv2.imread(str(self._layout.marker_template_path))
        vision = VisionEngine(ocr_reader=self._ocr_fn)
        hud = WorldHudSensor(self._c3_layout)
        small_done = 0
        big_done = 0
        sub_index = 0
        board_attempts = 0
        combat_tick = 0
        combat_started_at: float | None = None
        locked_on = False
        prev_dist_m: float | None = None
        est_mps = 4.0
        big_unlocked = False
        opened_records = False
        lease_stack: ExitStack | None = None
        stop_reason = BountyStopReason.COMPLETED_TARGET
        succeeded = True

        def _release_lease() -> None:
            nonlocal lease_stack
            if lease_stack is not None:
                st = lease_stack
                lease_stack = None
                st.close()

        try:
            with self._guard_context():
                while True:
                    if self._is_cancelled():
                        stop_reason, succeeded = BountyStopReason.CANCELLED, False
                        break
                    if (self._clock() - t_start) >= self._config.session_timeout_s:
                        stop_reason, succeeded = BountyStopReason.TIMEOUT, False
                        break
                    if combat_started_at is not None and (
                        (self._clock() - combat_started_at) >= self._config.combat_timeout_s
                    ):
                        stop_reason, succeeded = BountyStopReason.TIMEOUT, False
                        break

                    frame = capture_frame(self._controller)
                    state = classify_bounty_state(frame, self._ocr_fn, self._layout)
                    if state is not BountyState.COMBAT_ACTIVE:
                        _release_lease()

                    decision = self._stuck.observe(
                        state.value,
                        _fingerprint(frame),
                        animating=state in (BountyState.LOADING, BountyState.COMBAT_ACTIVE),
                    )
                    if decision.status == "abort":
                        stop_reason, succeeded = BountyStopReason.STUCK_ABORT, False
                        break
                    if decision.status == "recover":
                        self._telemetry.record_stuck_recovery()
                        self._click(self._layout.click_xy("neutral_dismiss"))

                    if state is BountyState.LOADING:
                        self._sleep(0.6)
                        continue
                    if state is BountyState.BOUNTY_RECORDS:
                        self._log("bounty_goto_board")
                        self._click(self._layout.click_xy("goto_board"))
                        self._sleep(1.5)
                        continue
                    if state is BountyState.BOUNTY_BOARD:
                        board_text = _entries_text(self._ocr_fn(frame, self._layout.roi("board_action")))
                        if _match_kw(board_text, self._layout.keywords("board_accept")) or _match_kw(
                            board_text, self._layout.keywords("board_view")
                        ):
                            self._log(f"bounty_board_click text={board_text!r}")
                            self._click(self._layout.click_xy("board_action"))
                            board_attempts = 0
                            self._sleep(1.4)
                        else:
                            board_attempts += 1
                            if board_attempts >= 4:
                                stop_reason = BountyStopReason.NO_BOUNTY_AVAILABLE
                                break
                            self._click(self._layout.click_xy("board_next"))
                            self._sleep(0.6)
                        continue
                    if state is BountyState.BOUNTY_DETAIL:
                        node_status = _entries_text(
                            self._ocr_fn(frame, self._layout.roi("detail_left_node_status"))
                        )
                        is_left_done = _match_kw(node_status, self._layout.keywords("node_complete"))
                        if (big_unlocked or is_left_done) and self._config.scope is BountyScope.ALL:
                            self._log("bounty_select_big_node")
                            self._click(self._layout.click_xy("big_bounty_node"))
                        else:
                            pts = self._layout.sub_node_positions
                            pos = pts[sub_index % len(pts)]
                            self._log(f"bounty_select_sub_node idx={sub_index} xy={pos}")
                            self._click(pos)
                            sub_index += 1
                        self._sleep(1.2)
                        continue
                    if state is BountyState.TARGET_PANEL:
                        self._log("bounty_track_target")
                        self._click(self._layout.click_xy("panel_track"))
                        self._sleep(1.4)
                        continue
                    if state is BountyState.MAP_FAST_TRAVEL:
                        self._log("bounty_fast_travel")
                        self._click(self._layout.click_xy("map_fast_travel"))
                        prev_dist_m = None
                        self._sleep(2.5)
                        continue
                    if state is BountyState.WORLD_APPROACH:
                        if not opened_records and small_done == 0 and big_done == 0 and not big_unlocked:
                            opened_records = True
                            self._open_bounty_records()
                            continue
                        prev_dist_m, est_mps = self._step_world_approach(
                            frame, vision, tpl, min_conf, prev_dist_m, est_mps
                        )
                        self._sleep(0.18)
                        continue
                    if state is BountyState.DIALOGUE:
                        self._log("bounty_advance_dialogue")
                        self._press_key(_VK_SPACE)
                        self._sleep(0.6)
                        continue
                    if state is BountyState.COMBAT_ACTIVE:
                        if combat_started_at is None:
                            combat_started_at = self._clock()
                        if lease_stack is None:
                            lease_stack = ExitStack()
                            lease_stack.enter_context(self._controls.foreground_lease())
                        if not locked_on:
                            self._controls.tap_lock_on()
                            locked_on = True
                        self._step_combat(frame, hud, combat_tick)
                        combat_tick += 1
                        continue
                    if state is BountyState.CHALLENGE_SUCCESS:
                        small_done += 1
                        big_unlocked = True
                        combat_started_at, combat_tick, locked_on = None, 0, False
                        self._stuck.reset()
                        self._log(f"bounty_small_cleared count={small_done}")
                        if (
                            self._config.scope is BountyScope.SMALL_ONLY
                            and small_done >= self._config.max_small
                        ):
                            stop_reason = BountyStopReason.SMALL_ONLY_DONE
                            self._click(self._layout.click_xy("close_x"))
                            break
                        self._click(self._layout.click_xy("victory_goto"))
                        self._sleep(1.5)
                        continue
                    if state is BountyState.BOUNTY_COMPLETE:
                        big_done += 1
                        big_unlocked = False
                        combat_started_at, combat_tick, locked_on = None, 0, False
                        self._stuck.reset()
                        self._log(f"bounty_big_cleared count={big_done}/{self._config.max_bounties}")
                        if big_done >= self._config.max_bounties:
                            stop_reason = BountyStopReason.COMPLETED_TARGET
                            self._click(self._layout.click_xy("complete_return"))
                            break
                        self._click(self._layout.click_xy("complete_other"))
                        self._sleep(1.5)
                        continue

                    self._telemetry.record_unknown_retry()
                    self._sleep(0.5)
        finally:
            _release_lease()

        return self._build_result(
            succeeded=succeeded,
            small_completed=small_done,
            big_completed=big_done,
            stop_reason=stop_reason,
            t_start=t_start,
        )
