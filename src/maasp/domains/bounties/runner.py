"""L3 `悬赏缉录` (Bounties) state machine reusing shared L1 3C & L2 SettingsGuard."""

from __future__ import annotations

import time
from collections.abc import Callable
from contextlib import AbstractContextManager, nullcontext
from typing import Any

import cv2
import numpy as np
from maa.controller import Controller

from maasp.ariadne import AutomationSettingsProfile, SettingsGuard
from maasp.c3 import (
    Actuators3C,
    CombatKernel,
    CombatKernelConfig,
    HomingConfig,
    MinimapRadarSensor,
    MoveDirection,
    WorldMarkerHomingSkill,
    load_c3_layout,
    load_marker_template,
)
from maasp.platform import InputBus, OcrEntry, OcrReader, normalize_ocr_text
from maasp.platform.config import DEFAULT_RESOURCE_DIR
from maasp.platform.controller import capture_frame
from maasp.platform.telemetry import RunTelemetry, StuckStateTracker
from maasp.vision import VisionEngine

from .catalog import BountyLayout, load_bounty_layout
from .models import BountyConfig, BountyRunResult, BountyScope, BountyState, BountyStopReason

_VK_ESC = 0x1B
_VK_SPACE = 0x20
_CLUE_EYE_TEMPLATE_PATH = DEFAULT_RESOURCE_DIR / "image" / "bounties" / "clue_eye_marker.png"


def _find_clue_reticle(frame_bgr: np.ndarray, template_bgr: np.ndarray | None) -> tuple[int, int] | None:
    if template_bgr is None or frame_bgr.size == 0:
        return None
    fh, fw = frame_bgr.shape[:2]
    th, tw = template_bgr.shape[:2]
    if fh < th or fw < tw:
        return None
    res = cv2.matchTemplate(
        cv2.cvtColor(frame_bgr, cv2.COLOR_BGR2GRAY),
        cv2.cvtColor(template_bgr, cv2.COLOR_BGR2GRAY),
        cv2.TM_CCOEFF_NORMED,
    )
    hud_x = round(fw * 0.73)
    hud_y = round(fh * 0.39)
    ctl_x = round(fw * 0.84)
    ctl_y = round(fh * 0.87)
    res[:hud_y, hud_x:] = 0.0
    res[ctl_y:, ctl_x:] = 0.0
    _, max_v, _, max_loc = cv2.minMaxLoc(res)
    if float(max_v) < 0.58:
        return None
    return (int(max_loc[0] + tw // 2), int(max_loc[1] + th // 2))


def _entries_text(entries: list[OcrEntry]) -> str:
    return " ".join(text for _, text in entries)


def _match_kw(text: str, keywords: tuple[str, ...]) -> bool:
    norm = normalize_ocr_text(text)
    return bool(norm) and any(normalize_ocr_text(kw) in norm for kw in keywords if kw)


def _fingerprint(frame_bgr: np.ndarray) -> bytes:
    small = cv2.resize(frame_bgr, (32, 18), interpolation=cv2.INTER_AREA)
    gray = cv2.cvtColor(small, cv2.COLOR_BGR2GRAY) if small.ndim == 3 else small
    return bytes((gray // 16).astype(np.uint8).tobytes())


def classify_active_bounty_fast(
    frame_bgr: np.ndarray,
    ocr_fn: OcrReader,
    layout: BountyLayout,
) -> BountyState | None:
    """Single-ROI fast check keeping CombatKernel hot loops at maximum FPS."""
    obj = _entries_text(ocr_fn(frame_bgr, layout.roi("combat_objective")))
    if _match_kw(obj, layout.keywords("combat_active")):
        return None
    return classify_bounty_state(frame_bgr, ocr_fn, layout)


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

    clue_hud = _entries_text(ocr_fn(frame_bgr, layout.roi("clue_hud")))
    clue_btn = _entries_text(ocr_fn(frame_bgr, layout.roi("clue_finish_btn")))
    if _match_kw(f"{clue_hud} {clue_btn}", layout.keywords("clue_observe")):
        return BountyState.CLUE_OBSERVE

    dlg_ctrl = _entries_text(ocr_fn(frame_bgr, layout.roi("dialogue_controls")))
    if _match_kw(dlg_ctrl, layout.keywords("dialogue_controls")):
        return BountyState.DIALOGUE
    menu_hdr = _entries_text(ocr_fn(frame_bgr, layout.roi("menu_header")))
    dlg = _entries_text(ocr_fn(frame_bgr, layout.roi("dialogue_area")))
    if dlg.strip() and not menu_hdr.strip():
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
        for _ in range(2):
            self._click(self._layout.click_xy("esc_next_page"))
            self._sleep(0.8)
            frame = capture_frame(self._controller)
            tiles = _entries_text(self._ocr_fn(frame, self._layout.roi("esc_p2_tiles")))
            if _match_kw(tiles, self._layout.keywords("esc_p2_bounty_tile")):
                self._click(self._layout.click_xy("esc_bounties_tile"))
                self._sleep(1.3)
                return
        self._log("bounty_esc_p2_tile_not_found")
        self._click(self._layout.click_xy("home_exit"))
        self._sleep(1.0)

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

    def _run_combat_session(
        self,
        radar_sensor: MinimapRadarSensor,
    ) -> tuple[BountyState, str, np.ndarray | None]:
        """Delegate active bounty combat to L1 zero-OCR ``CombatKernel`` (~20-30 Hz)."""
        kernel = CombatKernel(
            self._controller,
            self._controls,
            self._c3_layout,
            radar_sensor=radar_sensor,
            sleep_fn=self._sleep,
            clock_fn=self._clock,
        )
        kcfg = CombatKernelConfig(
            max_duration_s=self._config.combat_timeout_s,
            attack_hold_ms=self._config.attack_hold_ms,
            main_dps_slot=self._config.main_dps_slot,
        )

        def _check_exit(cf: np.ndarray) -> BountyState | None:
            return classify_active_bounty_fast(cf, self._ocr_fn, self._layout)

        kres = kernel.run(kcfg, check_exit=_check_exit, cancel_check=self._is_cancelled)
        self._log(
            f"bounty_kernel_done stop={kres.stop_reason} ticks={kres.ticks} "
            f"parries={kres.parries} dodges={kres.dodges} pre_alerts={kres.pre_alerts} "
            f"gap_closes={kres.gap_closes} elapsed_s={kres.elapsed_s:.2f}"
        )
        if kres.ticks > 0:
            self._telemetry.record_action((kres.elapsed_s * 1000.0) / float(kres.ticks))
        if kres.stop_reason == "cancelled":
            return BountyState.UNKNOWN, "cancelled", kres.last_frame
        if kres.stop_reason == "timeout":
            return BountyState.UNKNOWN, "timeout", kres.last_frame
        assert kres.exit_value is not None
        return kres.exit_value, "exit_predicate", kres.last_frame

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

        tpl = load_marker_template(self._layout.marker_template_path)
        clue_tpl = load_marker_template(_CLUE_EYE_TEMPLATE_PATH)
        vision = VisionEngine(ocr_reader=self._ocr_fn)
        radar = MinimapRadarSensor(self._c3_layout)
        homing = WorldMarkerHomingSkill(
            self._controller,
            self._controls,
            self._c3_layout,
            vision=vision,
            ocr_fn=self._ocr_fn,
            radar_sensor=radar,
            sleep_fn=self._sleep,
        )
        homing_cfg = HomingConfig(
            prompt_roi=self._layout.roi("interact_prompt"),
            prompt_terms=self._layout.keywords("interact_talk"),
            max_steps=16,
            interact_hold_ms=80,
            interact_settle_s=1.2,
            use_minimap_bearing=False,
            engage_attack_close=True,
        )
        small_done = 0
        big_done = 0
        sub_index = 0
        board_attempts = 0
        homing_failures = 0
        unknown_streak = 0
        clue_pan_step = 0
        big_unlocked = False
        opened_records = False
        pending_state: tuple[BountyState, np.ndarray | None] | None = None
        stop_reason = BountyStopReason.COMPLETED_TARGET
        succeeded = True

        with self._guard_context():
            while True:
                if self._is_cancelled():
                    stop_reason, succeeded = BountyStopReason.CANCELLED, False
                    break
                if (self._clock() - t_start) >= self._config.session_timeout_s:
                    stop_reason, succeeded = BountyStopReason.TIMEOUT, False
                    break

                if pending_state is not None:
                    state, pf = pending_state
                    pending_state = None
                    frame = pf if pf is not None else capture_frame(self._controller)
                else:
                    frame = capture_frame(self._controller)
                    state = classify_bounty_state(frame, self._ocr_fn, self._layout)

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
                    if state in (BountyState.DIALOGUE, BountyState.UNKNOWN):
                        self._log(f"bounty_recover_home state={state.value}")
                        self._click(self._layout.click_xy("home_exit"))
                    else:
                        self._click(self._layout.click_xy("neutral_dismiss"))

                if state is not BountyState.UNKNOWN:
                    unknown_streak = 0
                if state is BountyState.LOADING:
                    self._sleep(0.6)
                    continue
                if state is BountyState.BOUNTY_RECORDS:
                    opened_records = True
                    self._log("bounty_goto_board")
                    self._click(self._layout.click_xy("goto_board"))
                    self._sleep(1.5)
                    continue
                if state is BountyState.BOUNTY_BOARD:
                    opened_records = True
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
                    opened_records = True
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
                    opened_records = True
                    self._log("bounty_track_target")
                    self._click(self._layout.click_xy("panel_track"))
                    self._sleep(1.4)
                    continue
                if state is BountyState.MAP_FAST_TRAVEL:
                    opened_records = True
                    self._log("bounty_fast_travel")
                    self._click(self._layout.click_xy("map_fast_travel"))
                    self._sleep(2.5)
                    continue
                if state is BountyState.WORLD_APPROACH:
                    if not opened_records and small_done == 0 and big_done == 0 and not big_unlocked:
                        opened_records = True
                        self._open_bounty_records()
                        continue
                    if tpl is not None:
                        hr = homing.home(
                            tpl,
                            homing_cfg,
                            abort_if_state_changed=lambda cf: (
                                classify_bounty_state(cf, self._ocr_fn, self._layout)
                                is not BountyState.WORLD_APPROACH
                            ),
                            cancel_check=self._is_cancelled,
                        )
                        if hr.reached:
                            homing_failures = 0
                        else:
                            homing_failures += 1
                            self._log(
                                f"bounty_homing_failed count={homing_failures}/2 dist={hr.last_distance_m}"
                            )
                            if homing_failures >= 2:
                                stop_reason, succeeded = BountyStopReason.STUCK_ABORT, False
                                break
                    else:
                        self._controls.move(
                            MoveDirection.FORWARD, 320, sprint=False, cancel_check=self._is_cancelled
                        )
                    self._sleep(0.18)
                    continue
                if state is BountyState.CLUE_OBSERVE:
                    opened_records = True
                    clue_hud = _entries_text(self._ocr_fn(frame, self._layout.roi("clue_hud")))
                    clue_btn = _entries_text(self._ocr_fn(frame, self._layout.roi("clue_finish_btn")))
                    if _match_kw(f"{clue_hud} {clue_btn}", self._layout.keywords("clue_complete")):
                        self._log("bounty_clue_complete_finish")
                        self._click(self._layout.click_xy("clue_finish"))
                        clue_pan_step = 0
                        self._sleep(1.5)
                        continue
                    reticle = _find_clue_reticle(frame, clue_tpl)
                    if reticle is not None:
                        self._log(f"bounty_clue_click xy={reticle}")
                        self._click(reticle)
                        self._sleep(0.25)
                        self._click(reticle)
                        self._sleep(0.55)
                        continue
                    pan_dir = MoveDirection.BACKWARD if (clue_pan_step % 5) < 2 else MoveDirection.FORWARD
                    clue_pan_step += 1
                    self._log(f"bounty_clue_pan dir={pan_dir.value} step={clue_pan_step}")
                    self._controls.move(pan_dir, 620, sprint=False, cancel_check=self._is_cancelled)
                    self._sleep(0.35)
                    continue
                if state is BountyState.DIALOGUE:
                    choices = self._ocr_fn(frame, self._layout.roi("dialogue_choice_roi"))
                    if choices:
                        box, txt = choices[0]
                        cx, cy = box[0] + box[2] // 2, box[1] + box[3] // 2
                        self._log(f"bounty_dialogue_choice text={txt!r} xy=({cx},{cy})")
                        self._click((cx, cy))
                    else:
                        self._log("bounty_advance_dialogue")
                        self._press_key(_VK_SPACE)
                    self._sleep(0.35)
                    continue
                if state is BountyState.COMBAT_ACTIVE:
                    opened_records = True
                    next_state, kstop, last_f = self._run_combat_session(radar)
                    if kstop == "cancelled":
                        stop_reason, succeeded = BountyStopReason.CANCELLED, False
                        break
                    if kstop == "timeout":
                        stop_reason, succeeded = BountyStopReason.TIMEOUT, False
                        break
                    if next_state is not BountyState.UNKNOWN:
                        pending_state = (next_state, last_f)
                    continue
                if state is BountyState.CHALLENGE_SUCCESS:
                    small_done += 1
                    big_unlocked = True
                    self._stuck.reset()
                    self._log(f"bounty_small_cleared count={small_done}")
                    if self._config.scope is BountyScope.SMALL_ONLY and small_done >= self._config.max_small:
                        stop_reason = BountyStopReason.SMALL_ONLY_DONE
                        self._click(self._layout.click_xy("close_x"))
                        break
                    self._click(self._layout.click_xy("victory_goto"))
                    self._sleep(1.5)
                    continue
                if state is BountyState.BOUNTY_COMPLETE:
                    big_done += 1
                    big_unlocked = False
                    self._stuck.reset()
                    self._log(f"bounty_big_cleared count={big_done}/{self._config.max_bounties}")
                    if big_done >= self._config.max_bounties:
                        stop_reason = BountyStopReason.COMPLETED_TARGET
                        self._click(self._layout.click_xy("complete_return"))
                        break
                    self._click(self._layout.click_xy("complete_other"))
                    self._sleep(1.5)
                    continue

                unknown_streak += 1
                self._telemetry.record_unknown_retry()
                if opened_records and unknown_streak >= 3 and unknown_streak % 3 == 0:
                    self._log(f"bounty_unknown_map_recover streak={unknown_streak}")
                    self._press_key(_VK_ESC)
                    self._sleep(0.8)
                    self._open_bounty_records()
                    continue
                self._sleep(0.5)

        return self._build_result(
            succeeded=succeeded,
            small_completed=small_done,
            big_completed=big_done,
            stop_reason=stop_reason,
            t_start=t_start,
        )
