from __future__ import annotations

import time
from pathlib import Path
from typing import Any

from maa.context import Context
from maa.controller import Win32Controller
from maa.custom_action import CustomAction
from maa.define import MaaWin32InputMethodEnum, MaaWin32ScreencapMethodEnum

from .. import solver as solver_mod
from ..models import BoardSnapshot, GameState
from ..recognizers.board import BoardReaderRecognition
from ..recognizers.layout import UILayout
from ..recognizers.state import StateClassifierRecognition
from ..session import RunSession, snapshot_card_to_solver
from ..solver import (
    Card,
    DiscardAction,
    PlayAction,
    RunContext,
    WaxSealAction,
    choose_board_action,
    needs_informant_reorder,
    recommend_informant_order,
)
from .base import BaseCustomAction


class CardAction(BaseCustomAction):
    """Data-driven match-board executor (Wax Seal use, solver play/discard, Informant reorder).

    Autonomous mode (`mode == "auto"`):
    1. Reads current board via `BoardReaderRecognition` (supports 1..12+ overlapping cards).
    2. Syncs `RunSession` and checks `solver.choose_wax_seal_action` (when held Wax Seals exist).
    3. Optionally reorders Informants via `Seize` drag-swipe before playing.
    4. Queries `solver.choose_board_action`, selects target cards with lift verification, clicks
       `Play` / `Discard`, and polls until animation settles.
    """

    NAME = "SGCardAction"

    def __init__(
        self,
        session: RunSession | None = None,
        board_reader: BoardReaderRecognition | None = None,
        state_classifier: StateClassifierRecognition | None = None,
        *,
        layout: UILayout | None = None,
        resource_dir: Path | None = None,
    ) -> None:
        super().__init__(session=session, layout=layout, resource_dir=resource_dir)
        eff_res = resource_dir or (session.resource_dir if session else None)
        telemetry = session.telemetry if session else None
        self._board_reader = board_reader or BoardReaderRecognition(
            layout=self._layout,
            resource_dir=eff_res,
            telemetry=telemetry,
        )
        self._state_classifier = state_classifier or StateClassifierRecognition(
            layout=self._layout,
            resource_dir=eff_res,
            telemetry=telemetry,
        )

    def run(
        self,
        context: Context,
        argv: CustomAction.RunArg,
    ) -> CustomAction.RunResult:
        t0 = time.perf_counter()
        result = self._run_impl(context, argv)
        if self.session is not None:
            self.session.telemetry.record_action((time.perf_counter() - t0) * 1000.0)
        return result

    def _run_impl(
        self,
        context: Context,
        argv: CustomAction.RunArg,
    ) -> CustomAction.RunResult:
        params = self.merged_params(context, argv)
        mode = str(params.get("mode", "noop")).lower()
        session = self.session
        dry_run = bool(params.get("dry_run", False)) or (session.dry_run if session else False)

        if mode == "noop":
            return CustomAction.RunResult(success=True)

        if mode == "auto":
            return self._run_auto(context, argv, params, dry_run=dry_run)

        if dry_run:
            return CustomAction.RunResult(success=True)

        # Direct/explicit mode for unit tests and manual overrides
        delay_s = max(0, self.param_int(params, "click_delay_ms", 80)) / 1000.0
        card_points = params.get("card_points", [])
        if not isinstance(card_points, list):
            return CustomAction.RunResult(success=False)
        for pt in card_points:
            if not (isinstance(pt, (list, tuple)) and len(pt) == 2):
                return CustomAction.RunResult(success=False)
            if not self.click(context, int(pt[0]), int(pt[1])):
                return CustomAction.RunResult(success=False)
            if delay_s > 0:
                self.sleep_cancellable(context, delay_s)

        if mode in ("play", "discard"):
            confirm_point = params.get("confirm_point")
            if isinstance(confirm_point, (list, tuple)) and len(confirm_point) == 2:
                ok = self.click(context, int(confirm_point[0]), int(confirm_point[1]))
                return CustomAction.RunResult(success=ok)
            return CustomAction.RunResult(success=False)

        if mode == "select":
            return CustomAction.RunResult(success=True)

        return CustomAction.RunResult(success=False)

    def _run_auto(
        self,
        context: Context,
        argv: CustomAction.RunArg,
        params: dict[str, Any],
        *,
        dry_run: bool,
    ) -> CustomAction.RunResult:
        layout = self._layout
        frame = self.capture(context)
        if frame is None:
            return CustomAction.RunResult(success=False)

        board = self._board_reader.read_board(context, frame)
        if not board.interactive or not board.hand:
            stuck = self.observe_stuck_state(
                context,
                argv,
                state_name=str(GameState.MATCH_BOARD),
                frame=frame,
                animating=True,
                dry_run=dry_run,
            )
            if stuck == "abort":
                return CustomAction.RunResult(success=False)
            wait_s = self.param_float(params, "anim_wait_s", layout.timing_s("poll_interval", 0.45))
            if not dry_run and stuck == "ok":
                self.sleep_cancellable(context, wait_s)
            return CustomAction.RunResult(success=True)

        stuck = self.observe_stuck_state(
            context,
            argv,
            state_name=str(GameState.MATCH_BOARD),
            frame=frame,
            animating=False,
            dry_run=dry_run,
        )
        if stuck == "abort":
            return CustomAction.RunResult(success=False)
        if stuck == "recovered":
            return CustomAction.RunResult(success=True)

        session = self.session or RunSession()
        ctx = session.sync_from_board(board)
        cards = [snapshot_card_to_solver(c) for c in board.hand]

        # 1. Check whether a held Wax Seal should be applied before playing
        wax_action = self._query_wax_seal_action(cards, ctx, session)
        if wax_action is not None:
            return self._execute_wax_seal_action(
                context,
                board,
                wax_action,
                session=session,
                params=params,
                dry_run=dry_run,
            )

        # 2. Query board play/discard solver
        t_solve = time.perf_counter()
        decision = choose_board_action(cards, ctx)
        session.telemetry.record_solver((time.perf_counter() - t_solve) * 1000.0)

        if isinstance(decision, PlayAction):
            labels = [cards[i].short_label() for i in decision.card_indices]
            session.log(
                f"PLAY {labels} -> {decision.hand_type.display_name} "
                f"(est={decision.expected_score}, lethal={decision.is_lethal}; {decision.reason})"
            )
        else:
            labels = [cards[i].short_label() for i in decision.card_indices]
            session.log(f"DISCARD {labels} ({decision.reason})")

        if dry_run:
            return CustomAction.RunResult(success=True)

        # 3. Optional Informant vertical drag-reordering via Seize fallback before playing
        if (
            isinstance(decision, PlayAction)
            and session.enable_informant_reorder
            and session.win32_hwnd
            and needs_informant_reorder(ctx.informants)
        ):
            self._reorder_informants_with_seize(session)

        click_delay_s = self.param_float(
            params,
            "click_delay_s",
            layout.timing_s("card_click_delay", 0.18),
        )
        verify_selection = bool(params.get("verify_selection", True))
        if not self._select_cards(
            context,
            board,
            set(decision.card_indices),
            click_delay_s=click_delay_s,
            verify=verify_selection,
        ):
            return CustomAction.RunResult(success=False)

        if isinstance(decision, PlayAction):
            if not self.click(context, *layout.button("board_play")):
                return CustomAction.RunResult(success=False)
            played_cards = [cards[i] for i in decision.card_indices]
            session.record_play(played_cards, decision.hand_type)
            poll_timeout_s = self.param_float(
                params,
                "play_poll_timeout_s",
                layout.timing_s("play_poll_timeout", 11.0),
            )
        else:
            assert isinstance(decision, DiscardAction)
            if not self.click(context, *layout.button("board_discard")):
                return CustomAction.RunResult(success=False)
            poll_timeout_s = self.param_float(
                params,
                "discard_poll_timeout_s",
                layout.timing_s("discard_poll_timeout", 4.0),
            )

        if poll_timeout_s > 0:
            self._wait_for_board_settle(
                context,
                prev_plays=board.plays_left,
                prev_discards=board.discards_left,
                prev_score=board.current_score,
                timeout_s=poll_timeout_s,
                interval_s=self.param_float(
                    params,
                    "poll_interval_s",
                    layout.timing_s("poll_interval", 0.45),
                ),
            )

        return CustomAction.RunResult(success=True)

    @staticmethod
    def _query_wax_seal_action(
        cards: list[Card],
        ctx: RunContext,
        session: RunSession,
    ) -> WaxSealAction | None:
        """Invoke solver.choose_wax_seal_action when Wax Seals are held."""
        if not ctx.wax_seals:
            return None
        t0 = time.perf_counter()
        action = solver_mod.choose_wax_seal_action(cards, ctx.wax_seals, ctx)
        session.telemetry.record_solver((time.perf_counter() - t0) * 1000.0)
        return action

    def _execute_wax_seal_action(
        self,
        context: Context,
        board: BoardSnapshot,
        wax_action: WaxSealAction,
        *,
        session: RunSession,
        params: dict[str, Any],
        dry_run: bool,
    ) -> CustomAction.RunResult:
        """Execute Wax Seal: click slot -> click Use -> WAX_SEAL_TARGET -> select cards -> Confirm -> settle."""
        layout = self._layout
        seal_slot_idx = int(wax_action.seal_index)
        target_indices = [int(i) for i in wax_action.target_card_indices]
        seal_name = wax_action.seal_name or wax_action.seal_id or f"slot_{seal_slot_idx}"
        reason = wax_action.reason

        session.log(f"WAX_SEAL use slot={seal_slot_idx} ({seal_name}) targets={target_indices} ({reason})")
        if dry_run:
            return CustomAction.RunResult(success=True)

        total_seals = board.wax_seals_count or len(session.run_ctx.wax_seals) or 1
        seal_pt = layout.wax_seal_point(seal_slot_idx, total_seals=total_seals)
        use_pt = layout.wax_seal_use_point(seal_slot_idx, total_seals=total_seals)
        modal_delay_s = self.param_float(
            params,
            "modal_settle_delay_s",
            layout.timing_s("modal_settle_delay", 0.5),
        )
        click_delay_s = self.param_float(
            params,
            "click_delay_s",
            layout.timing_s("card_click_delay", 0.18),
        )

        # 1. Click Wax Seal slot -> open Use/Sell popup
        if not self.click(context, *seal_pt):
            return CustomAction.RunResult(success=False)
        self.sleep_cancellable(context, modal_delay_s)

        # 2. Click Use
        if not self.click(context, *use_pt):
            return CustomAction.RunResult(success=False)

        # 3. If seal targets cards, wait for WAX_SEAL_TARGET, select targets, click Confirm
        if target_indices:
            target_timeout_s = self.param_float(params, "wax_seal_target_timeout_s", 2.5)
            entered = self.poll_until(
                context,
                lambda: (
                    (f := self.capture(context)) is not None
                    and self._state_classifier.classify(context, f).state == GameState.WAX_SEAL_TARGET
                ),
                timeout_s=target_timeout_s,
                interval_s=min(0.25, max(0.05, click_delay_s)),
            )
            if not entered:
                session.log("Wax Seal Use did not reach WAX_SEAL_TARGET; re-observing board.")
                return CustomAction.RunResult(success=True)

            target_frame = self.capture(context)
            target_slots = (
                self._board_reader.detect_hand_slots(
                    target_frame,
                    expected_count=board.hand_count,
                    layout=layout,
                )
                if target_frame is not None
                else []
            )
            click_y = layout.hand_geometry.click_y
            for card_idx in target_indices:
                if 0 <= card_idx < len(target_slots):
                    sx, _sy, sw, _sh, _sel = target_slots[card_idx]
                    pt = (round(sx + sw / 2.0), click_y)
                elif 0 <= card_idx < len(board.hand):
                    pt = board.hand[card_idx].click_point
                else:
                    return CustomAction.RunResult(success=False)
                if not self.click(context, *pt):
                    return CustomAction.RunResult(success=False)
                self.sleep_cancellable(context, click_delay_s)

            if not self.click(context, *layout.button("wax_seal_confirm")):
                return CustomAction.RunResult(success=False)

        # 4. Poll until back on MATCH_BOARD with Wax Seal settled
        settle_timeout_s = self.param_float(params, "wax_seal_settle_timeout_s", 3.0)
        if settle_timeout_s > 0:
            self.sleep_cancellable(context, min(0.4, settle_timeout_s))
            self.poll_until(
                context,
                lambda: (
                    (f := self.capture(context)) is not None
                    and self._state_classifier.classify(context, f).state == GameState.MATCH_BOARD
                ),
                timeout_s=settle_timeout_s,
                interval_s=0.3,
            )

        session.record_wax_seal_use(seal_slot_idx)
        return CustomAction.RunResult(success=True)

    def _select_cards(
        self,
        context: Context,
        board: BoardSnapshot,
        desired: set[int],
        *,
        click_delay_s: float,
        verify: bool,
    ) -> bool:
        layout = self._layout
        currently_selected = {c.slot_index for c in board.hand if c.selected}
        extra = currently_selected - desired
        if len(extra) >= 2:
            self.click(context, *layout.button("board_reset"))
            self.sleep_cancellable(context, click_delay_s)
            currently_selected = set()

        to_toggle = sorted((desired - currently_selected) | (currently_selected - desired))
        for idx in to_toggle:
            if idx < 0 or idx >= len(board.hand):
                return False
            pt = board.hand[idx].click_point
            if not self.click(context, *pt):
                return False
            self.sleep_cancellable(context, click_delay_s)

        if not verify:
            return True

        for _ in range(2):
            fresh = self.capture(context)
            if fresh is None:
                return True
            slots = self._board_reader.detect_hand_slots(
                fresh,
                expected_count=board.hand_count,
                layout=layout,
            )
            if len(slots) != len(board.hand):
                return True
            actual = {i for i, slot in enumerate(slots) if slot[4]}
            diff = sorted(actual ^ desired)
            if not diff:
                return True
            for idx in diff:
                pt = board.hand[idx].click_point
                if not self.click(context, *pt):
                    return False
                self.sleep_cancellable(context, click_delay_s)

        return True

    def _wait_for_board_settle(
        self,
        context: Context,
        *,
        prev_plays: int | None,
        prev_discards: int | None,
        prev_score: int | None,
        timeout_s: float,
        interval_s: float,
    ) -> None:
        """Poll until Play/Discard animation completes and board settles or transitions state."""
        self.sleep_cancellable(context, min(0.6, timeout_s))

        def settled() -> bool:
            frame = self.capture(context)
            if frame is None:
                return True
            st = self._state_classifier.classify(context, frame)
            if st.state != GameState.MATCH_BOARD:
                return True
            if st.animating:
                return False
            board = self._board_reader.read_board(context, frame)
            if not board.interactive or board.hand_count == 0:
                return False
            changed = (
                (prev_plays is not None and board.plays_left is not None and board.plays_left != prev_plays)
                or (
                    prev_discards is not None
                    and board.discards_left is not None
                    and board.discards_left != prev_discards
                )
                or (
                    prev_score is not None
                    and board.current_score is not None
                    and board.current_score != prev_score
                )
            )
            return changed

        self.poll_until(context, settled, timeout_s=timeout_s, interval_s=interval_s)

    def _reorder_informants_with_seize(self, session: RunSession) -> None:
        """Drag-reorder Informants using a temporary Seize Win32Controller and ui_layout.json slot points."""
        informants = session.run_ctx.informants
        perm = recommend_informant_order(informants)
        slot_pts = self._layout.informant_slot_points_for_count(
            max(len(informants), session.run_ctx.max_informants),
            surface="board",
        )
        if perm == list(range(len(informants))) or len(informants) > len(slot_pts):
            return

        drag_ms = self._layout.timings_ms.get("informant_drag_duration", 600)
        try:
            seize_ctrl = Win32Controller(
                hWnd=session.win32_hwnd,
                screencap_method=int(MaaWin32ScreencapMethodEnum.FramePool),
                mouse_method=int(MaaWin32InputMethodEnum.Seize),
                keyboard_method=int(MaaWin32InputMethodEnum.Seize),
            )
            seize_ctrl.set_screenshot_target_short_side(self._layout.height)
            if not seize_ctrl.post_connection().wait().succeeded:
                return
            current = list(range(len(informants)))
            for target_pos, desired_orig in enumerate(perm):
                src_pos = current.index(desired_orig)
                if src_pos == target_pos:
                    continue
                sx, sy = slot_pts[src_pos]
                tx, ty = slot_pts[target_pos]
                seize_ctrl.post_swipe(sx, sy, tx, ty, drag_ms).wait()
                item = current.pop(src_pos)
                current.insert(target_pos, item)
            session.run_ctx.informants = [informants[i] for i in perm]
            for idx, inf in enumerate(session.run_ctx.informants):
                inf.slot_index = idx
            seize_ctrl.post_inactive().wait()
            session.log(f"Reordered Informants via Seize: {[i.name for i in session.run_ctx.informants]}")
        except Exception as exc:
            session.log(f"Informant reorder skipped: {exc}")
