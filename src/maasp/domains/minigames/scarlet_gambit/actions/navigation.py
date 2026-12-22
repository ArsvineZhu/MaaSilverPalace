from __future__ import annotations

import time
from pathlib import Path
from typing import Any

from maa.context import Context
from maa.custom_action import CustomAction
from maa.define import OCRResult
from maa.pipeline import JOCR, JRecognitionType

from ..models import GameState
from ..recognizers.layout import (
    UILayout,
    load_character_specs,
    load_ui_layout,
    resolve_character_spec,
)
from ..recognizers.state import StateClassifierRecognition
from ..session import RunSession
from .base import VK_ESCAPE, BaseCustomAction


def parse_difficulty_text(
    texts: list[str],
    *,
    layout: UILayout | None = None,
) -> int | None:
    """Parse Difficulty level (1..8) from bilingual OCR texts using ui_layout.json patterns."""
    ui = layout or load_ui_layout()
    return ui.parse_difficulty(texts)


def difficulty_button_point(
    difficulty: int,
    *,
    layout: UILayout | None = None,
) -> tuple[int, int]:
    """Return 1280x720 click coordinate for difficulty I..VIII from ui_layout.json."""
    ui = layout or load_ui_layout()
    return ui.difficulty_point(difficulty)


class NavigationAction(BaseCustomAction):
    """Data-driven handler for all Scarlet Gambit UI transitions outside card play & shop buys.

    Supports autonomous commands (`init`, `lobby`, `level_select`, `loading`, `round_start`,
    `round_success`, `scarlet_finale_prompt`, `victory_summary`, `reward_claim`,
    `defeat_summary`, `defeat_actions`, `dismiss_overlay`, `unknown_recover`) and direct
    test commands (`noop`, `enter_challenge`, `dismiss_modal`, `return_lobby`, `click_box`).
    """

    NAME = "SGNavigationAction"

    def __init__(
        self,
        session: RunSession | None = None,
        *,
        state_classifier: StateClassifierRecognition | None = None,
        layout: UILayout | None = None,
        resource_dir: Path | None = None,
    ) -> None:
        super().__init__(session=session, layout=layout, resource_dir=resource_dir)
        eff_res = resource_dir or (session.resource_dir if session else None)
        self._state_classifier = state_classifier or StateClassifierRecognition(
            layout=self._layout,
            resource_dir=eff_res,
            telemetry=session.telemetry if session else None,
        )
        self._characters = load_character_specs(eff_res)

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
        command = str(params.get("command", "noop")).lower()
        session = self.session
        layout = self._layout
        dry_run = bool(params.get("dry_run", False)) or (session.dry_run if session else False)

        if command == "noop":
            return CustomAction.RunResult(success=True)

        if command == "init":
            if session is not None:
                session.configure_from_params(params)
                session.log(
                    f"Init task: difficulty={session.difficulty}, character={session.character or 'auto'}, "
                    f"runs={session.target_runs}, finale_mode={session.finale_mode}, "
                    f"claim_rewards={session.claim_rewards}, reorder={session.enable_informant_reorder}"
                )
            return CustomAction.RunResult(success=True)

        if command == "unknown_recover":
            wait_s = self.param_float(params, "wait_s", 0.5)
            if session is not None:
                session.telemetry.record_unknown_retry()
            frame = self.capture(context)
            stuck = self.observe_stuck_state(
                context,
                argv,
                state_name=str(GameState.UNKNOWN),
                frame=frame,
                dry_run=dry_run,
            )
            if stuck == "abort":
                return CustomAction.RunResult(success=False)
            if stuck == "ok" and not dry_run:
                self.sleep_cancellable(context, wait_s)
            return CustomAction.RunResult(success=True)

        # --- Autonomous run-loop state handlers ---
        if command == "lobby":
            return self._handle_lobby(context, argv, params, dry_run=dry_run)

        if command == "level_select":
            return self._handle_level_select(context, argv, params, dry_run=dry_run)

        if command == "loading":
            wait_s = self.param_float(params, "wait_s", 0.5)
            stuck = self.observe_stuck_state(
                context,
                argv,
                state_name=str(GameState.LOADING),
                animating=True,
                dry_run=dry_run,
            )
            if stuck == "abort":
                return CustomAction.RunResult(success=False)
            if not dry_run and stuck == "ok":
                self.sleep_cancellable(context, wait_s)
            return CustomAction.RunResult(success=True)

        if command == "scarlet_finale_prompt":
            raw_mode = params.get("finale_mode")
            if raw_mode is not None:
                mode = str(raw_mode).strip().lower()
                claim = bool(params.get("claim_rewards", session.claim_rewards if session else False))
                enter_finale = mode == "finale" or (mode == "auto" and claim)
            elif session is not None:
                enter_finale = session.should_enter_scarlet_finale
            else:
                enter_finale = False

            target_pt = (
                layout.button("scarlet_finale_continue")
                if enter_finale
                else layout.button("scarlet_finale_tally")
            )
            if session:
                choice = "Scarlet Finale" if enter_finale else "Tally"
                session.log(f"Scarlet Finale prompt -> clicking {choice} {target_pt}")
            if dry_run:
                return CustomAction.RunResult(success=True)
            return CustomAction.RunResult(success=self.click(context, *target_pt))

        if command in ("round_start", "round_success", "victory_summary", "defeat_summary"):
            stuck = self.observe_stuck_state(
                context,
                argv,
                state_name=command,
                dry_run=dry_run,
            )
            if stuck == "abort":
                return CustomAction.RunResult(success=False)
            pt = layout.button("neutral_continue")
            if session:
                session.log(f"State {command} -> clicking continue {pt}")
            if dry_run:
                return CustomAction.RunResult(success=True)
            return CustomAction.RunResult(success=self.click(context, *pt))

        if command == "reward_claim":
            return self._handle_reward_claim(context, argv, params, dry_run=dry_run)

        if command == "defeat_actions":
            pt = layout.button("defeat_exit")
            if session:
                session.mark_run_finished(victory=False)
                session.log(f"Defeat Actions -> clicking Exit {pt}")
            if dry_run:
                return CustomAction.RunResult(success=True)
            return CustomAction.RunResult(success=self.click(context, *pt))

        if command == "dismiss_overlay":
            return self._handle_dismiss_overlay(context, argv, params, dry_run=dry_run)

        # --- Direct / legacy test commands ---
        if dry_run:
            return CustomAction.RunResult(success=True)

        if command == "dismiss_modal":
            return CustomAction.RunResult(success=self.click_key(context, VK_ESCAPE))

        if command in ("enter_challenge", "return_lobby", "click_box"):
            target_point = params.get("target_point")
            if isinstance(target_point, (list, tuple)) and len(target_point) == 2:
                x, y = int(target_point[0]), int(target_point[1])
            elif argv.box.w > 0 and argv.box.h > 0:
                x, y = self.rect_center(argv.box)
            else:
                return CustomAction.RunResult(success=False)
            return CustomAction.RunResult(success=self.click(context, x, y))

        return CustomAction.RunResult(success=False)

    def _extract_reco_detail(self, argv: CustomAction.RunArg) -> dict[str, Any]:
        if argv.reco_detail and argv.reco_detail.best_result is not None:
            detail = getattr(argv.reco_detail.best_result, "detail", None)
            if isinstance(detail, dict):
                return detail
        return {}

    def _handle_lobby(
        self,
        context: Context,
        argv: CustomAction.RunArg,
        params: dict[str, Any],
        *,
        dry_run: bool,
    ) -> CustomAction.RunResult:
        session = self.session
        layout = self._layout

        if session and session.should_stop_at_lobby:
            session.log(
                f"Target runs reached ({session.completed_runs}/{session.target_runs}); stopping at lobby."
            )
            context.override_next(argv.node_name, ["SG_Stop"])
            return CustomAction.RunResult(success=True)

        detail = self._extract_reco_detail(argv)
        challenge_locked = bool(detail.get("challenge_locked", False))

        requested_char = params.get("character", session.character if session else None)
        desired_spec = resolve_character_spec(requested_char, self._characters)
        cycle_delay_s = self.param_float(
            params,
            "character_cycle_delay_s",
            layout.timing_s("modal_settle_delay", 0.5),
        )

        # Read active Lobby character & cycle Q/E (< / >) if a specific character was requested
        frame = self.capture(context)
        active_spec = (
            self._state_classifier.read_lobby_character(context, frame) if frame is not None else None
        )

        if desired_spec is not None:
            desired_id = str(desired_spec["id"])
            if active_spec is None or str(active_spec.get("id")) != desired_id:
                if dry_run:
                    if session:
                        session.log(
                            f"Lobby dry-run: active={active_spec['id'] if active_spec else None}, "
                            f"would cycle to {desired_id}"
                        )
                    return CustomAction.RunResult(success=True)

                matched_spec, challenge_locked = self._cycle_lobby_character(
                    context,
                    active_spec=active_spec,
                    desired_spec=desired_spec,
                    delay_s=cycle_delay_s,
                )
                if matched_spec is None:
                    if session:
                        session.log(f"Lobby character selection failed for {desired_id!r}; re-observing.")
                    return CustomAction.RunResult(success=True)
                active_spec = matched_spec

        if active_spec is not None and session is not None:
            session.set_character(str(active_spec["id"]))

        if challenge_locked:
            if session:
                session.log(
                    f"Lobby Challenge button is locked for character={session.character_id or 'unknown'}; "
                    "stopping cleanly."
                )
            context.override_next(argv.node_name, ["SG_Stop"])
            return CustomAction.RunResult(success=False)

        challenge_pt = layout.button("lobby_challenge")
        if session:
            session.log(
                f"Lobby detected (character={session.character_id or 'auto'}) -> clicking Challenge {challenge_pt}"
            )
        if dry_run:
            return CustomAction.RunResult(success=True)
        return CustomAction.RunResult(success=self.click(context, *challenge_pt))

    def _cycle_lobby_character(
        self,
        context: Context,
        *,
        active_spec: dict[str, Any] | None,
        desired_spec: dict[str, Any],
        delay_s: float,
    ) -> tuple[dict[str, Any] | None, bool]:
        """Cycle Lobby characters via next/prev arrows (< / >) until desired character is verified."""
        layout = self._layout
        session = self.session
        desired_id = str(desired_spec["id"])
        total_chars = max(1, len(self._characters))
        desired_num = int(desired_spec.get("deck_number", 1))

        # Choose shortest direction around the ring when current deck number is known
        use_next = True
        if active_spec is not None and "deck_number" in active_spec:
            cur_num = int(active_spec["deck_number"])
            fwd = (desired_num - cur_num) % total_chars
            bwd = (cur_num - desired_num) % total_chars
            use_next = fwd <= bwd

        step_pt = layout.button("lobby_next_deck") if use_next else layout.button("lobby_prev_deck")
        max_steps = total_chars + 1

        for step in range(max_steps):
            if session:
                direction = "next(E/>)" if use_next else "prev(Q/<)"
                session.log(f"Lobby cycling {direction} step {step + 1}/{max_steps} toward {desired_id}")
            if not self.click(context, *step_pt):
                return None, False
            self.sleep_cancellable(context, delay_s)

            fresh = self.capture(context)
            if fresh is None:
                continue
            cand = self._state_classifier.read_lobby_character(context, fresh)
            if cand is not None and str(cand.get("id")) == desired_id:
                snap = self._state_classifier.classify(context, fresh)
                return cand, snap.challenge_locked

        return None, False

    def _handle_level_select(
        self,
        context: Context,
        argv: CustomAction.RunArg,
        params: dict[str, Any],
        *,
        dry_run: bool,
    ) -> CustomAction.RunResult:
        session = self.session
        layout = self._layout

        difficulty = self.param_int(params, "difficulty", session.difficulty if session else 1)
        verify_difficulty = bool(params.get("verify_difficulty", True))
        select_delay_s = self.param_float(
            params,
            "select_delay_s",
            layout.timing_s("level_select_delay", 0.4),
        )
        max_attempts = max(1, self.param_int(params, "select_attempts", 4))

        if session:
            session.reset_for_new_run()
            session.log(f"Level Select -> selecting Difficulty {difficulty} and clicking Begin")
        if dry_run:
            return CustomAction.RunResult(success=True)

        diff_pt = layout.difficulty_point(difficulty)
        selected_ok = False
        for attempt in range(max_attempts):
            if not self.click(context, *diff_pt):
                return CustomAction.RunResult(success=False)
            self.sleep_cancellable(context, select_delay_s)
            if not verify_difficulty:
                selected_ok = True
                break
            detected = self._read_selected_difficulty(context)
            if detected == difficulty:
                selected_ok = True
                break
            if session:
                session.log(
                    f"Level Select verify attempt {attempt + 1}/{max_attempts}: "
                    f"expected Difficulty {difficulty}, saw {detected}"
                )

        if verify_difficulty and not selected_ok:
            stuck = self.observe_stuck_state(
                context,
                argv,
                state_name=str(GameState.LEVEL_SELECT),
                dry_run=dry_run,
            )
            if stuck == "abort":
                return CustomAction.RunResult(success=False)
            return CustomAction.RunResult(success=True)

        begin_pt = layout.button("level_select_begin")
        return CustomAction.RunResult(success=self.click(context, *begin_pt))

    def _handle_reward_claim(
        self,
        context: Context,
        argv: CustomAction.RunArg,
        params: dict[str, Any],
        *,
        dry_run: bool,
    ) -> CustomAction.RunResult:
        session = self.session
        layout = self._layout
        detail = self._extract_reco_detail(argv)
        has_claim = detail.get("has_claim_rewards")
        claim = bool(params.get("claim_rewards", session.claim_rewards if session else False))

        # Post-claim Victory Reward screen (e.g. 39_scarlet_finale_rewards.png) has only Exit + Try Again
        if has_claim is False:
            exit_pt = layout.state_click_point(GameState.REWARD_CLAIM, "post_claim_exit")
            if session:
                session.mark_run_finished(victory=True)
                session.log(f"Reward Claim (post-claim) -> clicking Exit {exit_pt}")
            if dry_run:
                return CustomAction.RunResult(success=True)
            return CustomAction.RunResult(success=self.click(context, *exit_pt))

        if claim:
            claim_pt = layout.button("reward_claim")
            if session:
                session.log(f"Reward Claim -> clicking Claim Rewards {claim_pt}")
            if dry_run:
                return CustomAction.RunResult(success=True)
            return CustomAction.RunResult(success=self.click(context, *claim_pt))

        skip_pt = layout.button("reward_skip_and_exit")
        if session:
            session.mark_run_finished(victory=True)
            session.log(f"Reward Claim -> clicking Skip and Exit {skip_pt} (0 Free Time)")
        if dry_run:
            return CustomAction.RunResult(success=True)
        return CustomAction.RunResult(success=self.click(context, *skip_pt))

    def _handle_dismiss_overlay(
        self,
        context: Context,
        argv: CustomAction.RunArg,
        params: dict[str, Any],
        *,
        dry_run: bool,
    ) -> CustomAction.RunResult:
        session = self.session
        layout = self._layout
        detail = self._extract_reco_detail(argv)
        state_name = str(params.get("overlay_state", detail.get("state", ""))).lower()

        stuck = self.observe_stuck_state(
            context,
            argv,
            state_name=state_name or "overlay",
            dry_run=dry_run,
        )
        if stuck == "abort":
            return CustomAction.RunResult(success=False)

        if session:
            session.log(f"Dismissing overlay state={state_name or 'unknown'}")
        if dry_run:
            return CustomAction.RunResult(success=True)

        anchors = detail.get("matched_anchors", [])
        if isinstance(anchors, list) and "confirm_modal" in anchors:
            return CustomAction.RunResult(success=self.click(context, 755, 426))
        if state_name in (str(GameState.TUTORIAL_MODAL), "curio_exchange_tutorial"):
            return CustomAction.RunResult(success=self.click(context, *layout.button("tutorial_confirm")))
        if state_name == str(GameState.RULES_MODAL):
            return CustomAction.RunResult(success=self.click_key(context, VK_ESCAPE))
        if state_name == str(GameState.HAND_TYPES_OVERLAY):
            return CustomAction.RunResult(success=self.click(context, *layout.button("hand_types_dismiss")))
        if state_name == str(GameState.DECK_VIEW_POPUP):
            return CustomAction.RunResult(success=self.click(context, *layout.button("board_deck_toggle")))
        if state_name == str(GameState.WAX_SEAL_TARGET):
            return CustomAction.RunResult(success=self.click(context, *layout.button("wax_seal_cancel")))
        if state_name == str(GameState.PAUSED_MODAL):
            return CustomAction.RunResult(success=self.click(context, *layout.button("paused_continue")))
        return CustomAction.RunResult(success=self.click_key(context, VK_ESCAPE))

    def _read_selected_difficulty(self, context: Context) -> int | None:
        """Read the currently selected Difficulty header from Level Selection using ui_layout.json."""
        frame = self.capture(context)
        if frame is None:
            return None
        roi = self._layout.roi("level_select_difficulty")
        detail = context.run_recognition_direct(
            JRecognitionType.OCR,
            JOCR(roi=roi),
            frame,
        )
        if detail is None:
            return None
        texts = [
            r.text.strip()
            for r in detail.all_results
            if isinstance(r, OCRResult) and r.score >= 0.45 and r.text.strip()
        ]
        return self._layout.parse_difficulty(texts)
