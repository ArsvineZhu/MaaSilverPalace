from __future__ import annotations

import time
from pathlib import Path
from typing import Any

from maa.context import Context
from maa.custom_action import CustomAction

from ..models import GameState
from ..recognizers.layout import UILayout
from ..recognizers.shop import ShopReaderRecognition
from ..recognizers.state import StateClassifierRecognition
from ..session import RunSession, snapshot_shop_item_to_offer
from ..solver import ShopActionKind, ShopOfferKind, choose_shop_action
from .base import BaseCustomAction


class ShopAction(BaseCustomAction):
    """Data-driven Table Service shop executor (autonomous solver mode + explicit test mode)."""

    NAME = "SGShopAction"

    def __init__(
        self,
        session: RunSession | None = None,
        shop_reader: ShopReaderRecognition | None = None,
        state_classifier: StateClassifierRecognition | None = None,
        *,
        layout: UILayout | None = None,
        resource_dir: Path | None = None,
    ) -> None:
        super().__init__(session=session, layout=layout, resource_dir=resource_dir)
        eff_res = resource_dir or (session.resource_dir if session else None)
        telemetry = session.telemetry if session else None
        self._shop_reader = shop_reader or ShopReaderRecognition(
            layout=self._layout,
            resource_dir=eff_res,
            unknown_items_log_path=session.unknown_items_log_path if session else None,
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

        if mode not in ("buy", "reroll", "claim_reward", "leave"):
            return CustomAction.RunResult(success=False)

        target_point = params.get("target_point")
        if isinstance(target_point, (list, tuple)) and len(target_point) == 2:
            x, y = int(target_point[0]), int(target_point[1])
        elif argv.box.w > 0 and argv.box.h > 0:
            x, y = self.rect_center(argv.box)
        else:
            return CustomAction.RunResult(success=False)

        return CustomAction.RunResult(success=self.click(context, x, y))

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

        stuck = self.observe_stuck_state(
            context,
            argv,
            state_name=str(GameState.TABLE_SERVICE_SHOP),
            frame=frame,
            dry_run=dry_run,
        )
        if stuck == "abort":
            return CustomAction.RunResult(success=False)
        if stuck == "recovered":
            return CustomAction.RunResult(success=True)

        shop = self._shop_reader.read_shop(context, frame)
        session = self.session or RunSession()
        ctx = session.sync_from_shop(shop)
        offers = [snapshot_shop_item_to_offer(item) for item in shop.items]
        reroll_cost = shop.reroll_cost if shop.reroll_cost is not None else (4 + ctx.rerolls_this_shop)

        t_solve = time.perf_counter()
        decision = choose_shop_action(offers, ctx, reroll_cost=reroll_cost)
        session.telemetry.record_solver((time.perf_counter() - t_solve) * 1000.0)

        session.log(
            f"SHOP {decision.action.value} slot={decision.slot_index} "
            f"item={decision.offer_name!r} cost={decision.cost} ({decision.reason})"
        )

        if dry_run:
            return CustomAction.RunResult(success=True)

        if decision.action is ShopActionKind.BUY and decision.slot_index is not None:
            matching_items = [i for i in shop.items if i.slot_index == decision.slot_index]
            matching_offers = [o for o in offers if o.slot_index == decision.slot_index]
            if not matching_items or not matching_offers:
                return CustomAction.RunResult(success=False)
            item = matching_items[0]
            offer = matching_offers[0]

            if not self.click(context, *item.purchase_point):
                return CustomAction.RunResult(success=False)
            session.record_purchase(offer)

            if offer.kind is ShopOfferKind.DRINK:
                drink_timeout_s = self.param_float(
                    params,
                    "drink_settle_timeout_s",
                    layout.timing_s("drink_settle_timeout", 5.5),
                )
                if drink_timeout_s > 0:
                    self._wait_for_shop_return(context, timeout_s=drink_timeout_s)
            else:
                buy_delay_s = self.param_float(
                    params,
                    "buy_delay_s",
                    layout.timing_s("shop_buy_delay", 0.45),
                )
                self.sleep_cancellable(context, buy_delay_s)
            return CustomAction.RunResult(success=True)

        if decision.action is ShopActionKind.REROLL:
            if not self.click(context, *shop.reroll_point):
                return CustomAction.RunResult(success=False)
            session.record_reroll(decision.cost or reroll_cost)
            reroll_delay_s = self.param_float(
                params,
                "reroll_delay_s",
                layout.timing_s("shop_reroll_delay", 0.55),
            )
            self.sleep_cancellable(context, reroll_delay_s)
            return CustomAction.RunResult(success=True)

        # ShopActionKind.NEXT_ROUND
        if not self.click(context, *shop.next_round_point):
            return CustomAction.RunResult(success=False)
        next_round_delay_s = self.param_float(
            params,
            "next_round_delay_s",
            layout.timing_s("shop_next_round_delay", 0.8),
        )
        self.sleep_cancellable(context, next_round_delay_s)
        return CustomAction.RunResult(success=True)

    def _wait_for_shop_return(self, context: Context, *, timeout_s: float) -> None:
        """Wait through the full-screen Drink upgrade animation until Table Service reappears."""
        self.sleep_cancellable(context, min(1.0, timeout_s))

        def shop_visible() -> bool:
            frame = self.capture(context)
            if frame is None:
                return True
            st = self._state_classifier.classify(context, frame)
            return st.state == GameState.TABLE_SERVICE_SHOP

        self.poll_until(
            context,
            shop_visible,
            timeout_s=timeout_s,
            interval_s=self._layout.timing_s("poll_interval", 0.4),
        )
