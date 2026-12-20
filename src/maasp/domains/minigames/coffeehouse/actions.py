from __future__ import annotations

import time
from typing import Any

import numpy as np
from maa.context import Context
from maa.custom_action import CustomAction

from maasp.game.navigation import ANCHOR_MAIN_WORLD
from maasp.platform.runtime import PlatformCustomAction

from .models import (
    CoffeehouseMode,
    CoffeehouseSession,
    CoffeehouseState,
    MatchStep,
    OrderMatchResult,
    StageInfo,
    TileActionPlan,
    TileDecisionKind,
)
from .vision import CoffeehouseLayout, FastIngredientMatcher, load_coffeehouse_layout, plan_tile_clicks

COFFEEHOUSE_LOBBY_ANCHOR = "/minigames/coffeehouse/lobby"
DEFAULT_MAX_TICKS = 600
DEFAULT_MATCH_TIMEOUT_S = 140.0


class CoffeehouseMatchAction(PlatformCustomAction):
    """Layer 2 zero-OCR fast-loop CustomAction for the Coffeehouse (`咖啡工坊`) minigame.

    Strictly isolated inside Layer 2 (`domains/minigames/coffeehouse/`):
    - Imports ONLY `maasp.platform` and `maasp.game` (zero cross-domain coupling).
    - Default `claim_rewards=False` enforces the MaaSP 0-Stamina (0 Free Time) guardrail
      by always clicking `跳过并退出` (Skip & Exit) on settlement.
    - Registered under `SP_Coffee_MatchLoop` via `maasp.composition.register_components`.
    """

    NAME = "SP_Coffee_MatchLoop"

    def __init__(
        self,
        *,
        session: CoffeehouseSession | None = None,
        layout: CoffeehouseLayout | None = None,
        matcher: FastIngredientMatcher | None = None,
    ) -> None:
        super().__init__()
        self.session = session or CoffeehouseSession()
        self.layout = layout or load_coffeehouse_layout()
        self.matcher = matcher or FastIngredientMatcher(self.layout)

    def select_target_stage(self, stages: list[StageInfo]) -> StageInfo | None:
        """Choose which lobby stage card to play based on session mode and unlock state."""
        unlocked = [st for st in stages if st.unlocked]
        if not unlocked:
            return None
        if self.session.mode is CoffeehouseMode.FAST_FARM:
            return unlocked[-1]
        if 0 <= self.session.stage_index < len(stages) and stages[self.session.stage_index].unlocked:
            return stages[self.session.stage_index]
        zero_star = [st for st in unlocked if st.stars == 0]
        return zero_star[0] if zero_star else unlocked[-1]

    def evaluate_match_frame(
        self,
        frame_bgr: np.ndarray,
        step: MatchStep,
        *,
        use_hsv_fallback: bool = False,
    ) -> tuple[OrderMatchResult, TileActionPlan]:
        """Run `< 5ms` zero-OCR recognition + deterministic tile click planning on one frame."""
        result = self.matcher.match_order_self_template(frame_bgr, step)
        if not result.required_tiles and use_hsv_fallback and step is MatchStep.BEANS:
            result = self.matcher.match_order_hsv(frame_bgr, step)

        selected = self.matcher.detect_selected_tiles(frame_bgr, step)
        if result.required_tiles:
            # Always update planned_tiles while selection is empty so faded-in slot 1 (cup size) is captured
            if not selected or step not in self.session.planned_tiles:
                self.session.planned_tiles[step] = result.required_tiles
        elif step is MatchStep.MIX:
            self.session.planned_tiles[step] = ()

        planned = self.session.planned_tiles.get(step, ())
        next_active = self.matcher.is_next_button_active(frame_bgr)
        beans_primary_count = int(self.layout.match["tile_grid"]["beans_primary_count"])
        plan = plan_tile_clicks(
            planned,
            selected,
            next_active=next_active,
            step=step,
            allow_extra_ingredients=self.session.allow_extra_ingredients,
            beans_primary_count=beans_primary_count,
        )
        return result, plan

    def decide_settlement_click(self, frame_bgr: np.ndarray) -> tuple[str, tuple[int, int]]:
        """Enforce the 0-Stamina default guardrail and insufficient-stamina red-digit guard."""
        if not self.session.claim_rewards:
            return ("skip_exit_zero_stamina", self.layout.match_button("settlement_skip_exit"))
        if self.matcher.is_reward_cost_insufficient(frame_bgr):
            return ("abort_insufficient_free_time", self.layout.match_button("settlement_skip_exit"))
        return ("claim_reward_opt_in", self.layout.match_button("settlement_claim"))

    def execute_tile_plan(
        self,
        context: Context,
        plan: TileActionPlan,
        *,
        step: MatchStep,
    ) -> bool:
        """Execute a single tile click, serve click, or undo click (honoring `dry_run`)."""
        if plan.kind is TileDecisionKind.WAIT:
            return True

        if plan.kind is TileDecisionKind.CLICK_TILE and plan.tile_index is not None:
            cx, cy = self.layout.tile_center(plan.tile_index)
            self.session.log(f"coffee:{step.value}:click_tile:{plan.tile_index}@({cx},{cy})")
            if self.session.dry_run:
                return True
            ok = self.click(context, cx, cy)
            self.sleep_cancellable(context, 0.16)
            return ok

        if plan.kind is TileDecisionKind.SERVE_NEXT:
            nx, ny = (
                int(self.layout.match["next_button"]["click_xy"][0]),
                int(self.layout.match["next_button"]["click_xy"][1]),
            )
            self.session.log(f"coffee:{step.value}:serve_next@({nx},{ny})")
            if step is MatchStep.MIX:
                self.session.cups_completed += 1
            self.session.planned_tiles.clear()
            self.session.consecutive_resets = 0
            if self.session.dry_run:
                return True
            ok = self.click(context, nx, ny)
            self.sleep_cancellable(context, 0.45 if step is MatchStep.BEANS else 1.1)
            return ok

        if plan.kind is TileDecisionKind.RESET_ORDER:
            self.session.consecutive_resets += 1
            undo_xs: list[int] = self.layout.match["buttons"]["reset_undo_xs"]
            rx = int(undo_xs[min(1, len(undo_xs) - 1)])
            ry = int(self.layout.match["buttons"]["reset_undo_y"])
            self.session.log(f"coffee:{step.value}:reset_order@({rx},{ry}) ({plan.reason})")
            if self.session.dry_run:
                return True
            ok = self.click(context, rx, ry)
            self.sleep_cancellable(context, 0.30)
            return ok

        return True

    def _is_lobby_frame(self, frame_bgr: np.ndarray) -> list[StageInfo] | None:
        stages = self.matcher.read_lobby_stages(frame_bgr)
        if not stages or not stages[0].unlocked:
            return None
        # Lobby always has dark background on the right panel and bright unlocked cards on left
        if self.matcher.detect_match_step(frame_bgr) is not None:
            return None
        if self.matcher.is_settlement_screen(frame_bgr):
            return None
        return stages

    def run(
        self,
        context: Context,
        argv: CustomAction.RunArg,
    ) -> CustomAction.RunResult:
        """Full zero-OCR fast-loop Coffeehouse driver invoked by `SP_Coffee_PlayMatch`."""
        t0 = time.perf_counter()
        params = self.merged_params(context, argv)
        self.session.configure_from_params(params)

        if self.session.target_runs <= 0:
            self.session.log(
                f"SP_Coffee_MatchLoop skipped (runs=0, anchor={COFFEEHOUSE_LOBBY_ANCHOR}, world={ANCHOR_MAIN_WORLD})"
            )
            self.session.telemetry.record_action((time.perf_counter() - t0) * 1000.0)
            return CustomAction.RunResult(success=True)

        timeout_s = self.param_float(params, "timeout_s", DEFAULT_MATCH_TIMEOUT_S)
        deadline = time.monotonic() + max(10.0, timeout_s)
        prev_step: MatchStep | None = None
        entered_match = False

        while time.monotonic() < deadline:
            if context.tasker.stopping:
                self.session.log("SP_Coffee_MatchLoop cancelled by Tasker")
                return CustomAction.RunResult(success=False)

            frame = self.capture(context)
            if frame is None:
                self.session.log("SP_Coffee_MatchLoop failed: unable to capture frame")
                return CustomAction.RunResult(success=False)

            # 1. Settlement screen (0-Stamina default -> Skip & Exit!)
            if self.matcher.is_settlement_screen(frame):
                self.session.last_state = CoffeehouseState.SETTLEMENT_REWARD
                reason, (sx, sy) = self.decide_settlement_click(frame)
                self.session.log(
                    f"SP_Coffee_MatchLoop settlement decision={reason}@({sx},{sy}) "
                    f"cups={self.session.cups_completed} run={self.session.completed_runs + 1}/{self.session.target_runs}"
                )
                if self.session.dry_run:
                    self.session.completed_runs += 1
                    break
                if reason == "claim_reward_opt_in":
                    self.click(context, sx, sy)
                    self.session.rewards_claimed += 1
                    self.sleep_cancellable(context, 1.5)
                    # Exit back to lobby cleanly after claiming
                    ex, ey = self.layout.match_button("settlement_skip_exit")
                    self.click(context, ex, ey)
                else:
                    self.click(context, sx, sy)
                self.session.completed_runs += 1
                self.session.reset_for_new_run()
                prev_step = None
                self.sleep_cancellable(context, 3.0)
                if reason == "abort_insufficient_free_time":
                    break
                continue

            # 2. Active in-match Step 0 (BEANS) / Step 1 (MIX)
            step = self.matcher.detect_match_step(frame)
            if step is not None:
                entered_match = True
                self.session.last_state = (
                    CoffeehouseState.MATCH_STEP_MIX
                    if step is MatchStep.MIX
                    else CoffeehouseState.MATCH_STEP_BEANS
                )
                # Brief settle on fresh BEANS transition so order icons finish fading in
                if step is MatchStep.BEANS and prev_step is not MatchStep.BEANS:
                    prev_step = step
                    self.sleep_cancellable(context, 0.22)
                    continue
                prev_step = step

                match_res, plan = self.evaluate_match_frame(frame, step)
                self.session.telemetry.record_board_read(match_res.elapsed_ms)
                if self.session.dry_run:
                    self.session.log(
                        f"SP_Coffee_MatchLoop dry_run step={step.value} req={match_res.required_tiles} "
                        f"plan={plan.kind.value} ({match_res.elapsed_ms:.2f}ms)"
                    )
                    break
                if plan.kind is TileDecisionKind.WAIT:
                    self.sleep_cancellable(context, 0.12)
                else:
                    self.execute_tile_plan(context, plan, step=step)
                continue

            prev_step = None

            # 3. Lobby screen (start next run or finish when target_runs reached)
            lobby_stages = self._is_lobby_frame(frame)
            if lobby_stages is not None:
                self.session.last_state = CoffeehouseState.LOBBY_DAILY
                if self.session.completed_runs >= self.session.target_runs:
                    self.session.log(
                        f"SP_Coffee_MatchLoop finished cleanly at lobby "
                        f"({self.session.completed_runs}/{self.session.target_runs} runs, "
                        f"rewards_claimed={self.session.rewards_claimed})"
                    )
                    self.session.telemetry.record_action((time.perf_counter() - t0) * 1000.0)
                    return CustomAction.RunResult(success=True)

                chosen = self.select_target_stage(lobby_stages)
                if chosen is None:
                    self.session.log("SP_Coffee_MatchLoop failed: no unlocked stages in lobby")
                    return CustomAction.RunResult(success=False)

                if self.session.dry_run:
                    self.session.log(
                        f"SP_Coffee_MatchLoop dry_run lobby stage={chosen.stage_id} stars={chosen.stars}"
                    )
                    break

                if not chosen.selected:
                    self.session.log(f"coffee:lobby:select_stage:{chosen.stage_id}@{chosen.click_point}")
                    self.click(context, *chosen.click_point)
                    self.sleep_cancellable(context, 0.55)
                    continue

                sx, sy = self.layout.lobby_point("daily_start")
                self.session.log(f"coffee:lobby:start_stage:{chosen.stage_id}@({sx},{sy})")
                self.session.reset_for_new_run()
                self.click(context, sx, sy)
                self.sleep_cancellable(context, 2.5)
                continue

            # 4. Loading / pour / celebration transition
            self.sleep_cancellable(context, 0.25 if entered_match else 0.4)

        self.session.telemetry.record_action((time.perf_counter() - t0) * 1000.0)
        succeeded = self.session.dry_run or self.session.completed_runs >= self.session.target_runs
        return CustomAction.RunResult(success=succeeded)


def create_coffeehouse_actions(
    *,
    session: CoffeehouseSession | None = None,
    layout: CoffeehouseLayout | None = None,
) -> dict[str, CustomAction]:
    """Instantiate Layer 2 Coffeehouse custom actions (ready for Layer 3 composition wiring)."""
    action = CoffeehouseMatchAction(session=session, layout=layout)
    return {CoffeehouseMatchAction.NAME: action}


def describe_module_anchors() -> dict[str, Any]:
    """Expose Coffeehouse canonical HSM mount metadata for Layer 3 registration."""
    return {
        "domain": "coffeehouse",
        "subtree_anchor": COFFEEHOUSE_LOBBY_ANCHOR,
        "world_anchor": ANCHOR_MAIN_WORLD,
        "default_max_ticks": DEFAULT_MAX_TICKS,
    }
