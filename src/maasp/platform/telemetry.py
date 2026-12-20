from __future__ import annotations

import json
import statistics
import time
from collections.abc import Generator
from contextlib import contextmanager
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any, Literal

StuckStatus = Literal["ok", "recover", "abort"]


@dataclass(frozen=True)
class StuckDecision:
    """Bounded recovery decision emitted by StuckStateTracker."""

    status: StuckStatus
    repeats: int
    reason: str = ""


class StuckStateTracker:
    """Detects repeated identical states/frames or sustained UNKNOWN frames and bounds recovery.

    Prevents infinite automation loops when a transient tooltip, modal, or unrecognized screen
    blocks progress by requesting a bounded recovery step before aborting cleanly.
    """

    def __init__(
        self,
        *,
        warn_threshold: int = 4,
        max_repeats: int = 8,
        max_unknown_retries: int = 12,
    ) -> None:
        self.warn_threshold = max(2, int(warn_threshold))
        self.max_repeats = max(self.warn_threshold + 1, int(max_repeats))
        self.max_unknown_retries = max(self.warn_threshold, int(max_unknown_retries))

        self._last_key: tuple[str, bytes] | None = None
        self._consecutive_repeats: int = 0
        self._consecutive_unknown: int = 0
        self._recovery_attempts: int = 0

    def reset(self) -> None:
        self._last_key = None
        self._consecutive_repeats = 0
        self._consecutive_unknown = 0
        self._recovery_attempts = 0

    @property
    def consecutive_repeats(self) -> int:
        return self._consecutive_repeats

    @property
    def consecutive_unknown(self) -> int:
        return self._consecutive_unknown

    @property
    def recovery_attempts(self) -> int:
        return self._recovery_attempts

    def observe(
        self,
        state: str,
        frame_fp: bytes,
        *,
        animating: bool = False,
    ) -> StuckDecision:
        """Record one observed (state, frame_fingerprint) step and advise ok / recover / abort."""
        if state == "unknown":
            self._last_key = None
            self._consecutive_repeats = 0
            self._consecutive_unknown += 1
            if self._consecutive_unknown >= self.max_unknown_retries:
                return StuckDecision(
                    status="abort",
                    repeats=self._consecutive_unknown,
                    reason=(
                        f"Unknown state repeated {self._consecutive_unknown} consecutive times "
                        f"(limit={self.max_unknown_retries})."
                    ),
                )
            if self._consecutive_unknown % self.warn_threshold == 0:
                self._recovery_attempts += 1
                return StuckDecision(
                    status="recover",
                    repeats=self._consecutive_unknown,
                    reason=f"Unknown state repeated {self._consecutive_unknown} times; attempting recovery.",
                )
            return StuckDecision(status="ok", repeats=self._consecutive_unknown)

        self._consecutive_unknown = 0
        key = (state, frame_fp)
        if key == self._last_key:
            self._consecutive_repeats += 1
        else:
            self._last_key = key
            self._consecutive_repeats = 1
            return StuckDecision(status="ok", repeats=1)

        multiplier = 2 if (animating or state == "loading") else 1
        eff_warn = self.warn_threshold * multiplier
        eff_max = self.max_repeats * multiplier

        if self._consecutive_repeats >= eff_max:
            return StuckDecision(
                status="abort",
                repeats=self._consecutive_repeats,
                reason=(
                    f"State {state!r} stuck on identical frame for {self._consecutive_repeats} polls "
                    f"(limit={eff_max})."
                ),
            )
        if self._consecutive_repeats >= eff_warn and (self._consecutive_repeats - eff_warn) % 2 == 0:
            self._recovery_attempts += 1
            return StuckDecision(
                status="recover",
                repeats=self._consecutive_repeats,
                reason=(
                    f"State {state!r} repeated {self._consecutive_repeats} times on identical frame; "
                    "attempting bounded recovery."
                ),
            )
        return StuckDecision(status="ok", repeats=self._consecutive_repeats)


def summarize_timings_ms(samples: list[float]) -> dict[str, float | int]:
    """Compute compact percentile and aggregate statistics for a series of millisecond timings."""
    if not samples:
        return {
            "count": 0,
            "total_ms": 0.0,
            "mean_ms": 0.0,
            "p50_ms": 0.0,
            "p95_ms": 0.0,
            "max_ms": 0.0,
        }
    ordered = sorted(samples)
    n = len(ordered)
    p95_idx = min(n - 1, max(0, int(0.95 * (n - 1))))
    total = sum(ordered)
    return {
        "count": n,
        "total_ms": round(total, 2),
        "mean_ms": round(total / n, 2),
        "p50_ms": round(float(statistics.median(ordered)), 2),
        "p95_ms": round(float(ordered[p95_idx]), 2),
        "max_ms": round(float(ordered[-1]), 2),
    }


@dataclass
class RunTelemetry:
    """Lightweight per-step timing and robustness metrics for MaaSP automation runs."""

    state_classify_ms: list[float] = field(default_factory=list)
    board_read_ms: list[float] = field(default_factory=list)
    solver_ms: list[float] = field(default_factory=list)
    shop_read_ms: list[float] = field(default_factory=list)
    action_ms: list[float] = field(default_factory=list)

    total_nodes: int = 0
    unknown_state_retries: int = 0
    stuck_recoveries: int = 0
    state_counts: dict[str, int] = field(default_factory=dict)

    started_monotonic: float = field(default_factory=time.perf_counter)
    finished_monotonic: float | None = None

    def reset(self) -> None:
        self.state_classify_ms.clear()
        self.board_read_ms.clear()
        self.solver_ms.clear()
        self.shop_read_ms.clear()
        self.action_ms.clear()
        self.total_nodes = 0
        self.unknown_state_retries = 0
        self.stuck_recoveries = 0
        self.state_counts.clear()
        self.started_monotonic = time.perf_counter()
        self.finished_monotonic = None

    def mark_finished(self) -> None:
        self.finished_monotonic = time.perf_counter()

    @property
    def elapsed_s(self) -> float:
        end = self.finished_monotonic if self.finished_monotonic is not None else time.perf_counter()
        return max(0.0, end - self.started_monotonic)

    def record_state_classify(self, duration_ms: float, state: str | None = None) -> None:
        self.state_classify_ms.append(float(duration_ms))
        if state:
            self.state_counts[state] = self.state_counts.get(state, 0) + 1

    def record_board_read(self, duration_ms: float) -> None:
        self.board_read_ms.append(float(duration_ms))

    def record_solver(self, duration_ms: float) -> None:
        self.solver_ms.append(float(duration_ms))

    def record_shop_read(self, duration_ms: float) -> None:
        self.shop_read_ms.append(float(duration_ms))

    def record_action(self, duration_ms: float, *, nodes: int = 1) -> None:
        self.action_ms.append(float(duration_ms))
        self.total_nodes += max(0, int(nodes))

    def record_unknown_retry(self) -> None:
        self.unknown_state_retries += 1

    def record_stuck_recovery(self) -> None:
        self.stuck_recoveries += 1

    @contextmanager
    def measure(self, metric: str) -> Generator[None]:
        """Context manager recording elapsed milliseconds into one of the five step timing lists."""
        t0 = time.perf_counter()
        try:
            yield
        finally:
            elapsed_ms = (time.perf_counter() - t0) * 1000.0
            if metric == "state_classify_ms":
                self.record_state_classify(elapsed_ms)
            elif metric == "board_read_ms":
                self.record_board_read(elapsed_ms)
            elif metric == "solver_ms":
                self.record_solver(elapsed_ms)
            elif metric == "shop_read_ms":
                self.record_shop_read(elapsed_ms)
            elif metric == "action_ms":
                self.record_action(elapsed_ms)
            else:
                raise ValueError(f"Unknown telemetry metric: {metric!r}")

    def to_dict(self) -> dict[str, Any]:
        return {
            "elapsed_s": round(self.elapsed_s, 3),
            "total_nodes": self.total_nodes,
            "unknown_state_retries": self.unknown_state_retries,
            "stuck_recoveries": self.stuck_recoveries,
            "state_counts": dict(sorted(self.state_counts.items())),
            "timings": {
                "state_classify_ms": summarize_timings_ms(self.state_classify_ms),
                "board_read_ms": summarize_timings_ms(self.board_read_ms),
                "solver_ms": summarize_timings_ms(self.solver_ms),
                "shop_read_ms": summarize_timings_ms(self.shop_read_ms),
                "action_ms": summarize_timings_ms(self.action_ms),
            },
        }

    def format_console_summary(self) -> str:
        data = self.to_dict()
        timings = data["timings"]
        lines = [
            (
                f"Telemetry Summary: elapsed={data['elapsed_s']:.2f}s "
                f"nodes={data['total_nodes']} "
                f"unknown_retries={data['unknown_state_retries']} "
                f"stuck_recoveries={data['stuck_recoveries']}"
            ),
            f"{'Stage':<18} {'Count':>5} {'p50(ms)':>8} {'p95(ms)':>8} {'max(ms)':>8} {'total(ms)':>10}",
            f"{'-' * 18} {'-' * 5} {'-' * 8} {'-' * 8} {'-' * 8} {'-' * 10}",
        ]
        for key in (
            "state_classify_ms",
            "board_read_ms",
            "solver_ms",
            "shop_read_ms",
            "action_ms",
        ):
            st = timings[key]
            lines.append(
                f"{key:<18} {st['count']:>5} {st['p50_ms']:>8.2f} "
                f"{st['p95_ms']:>8.2f} {st['max_ms']:>8.2f} {st['total_ms']:>10.2f}"
            )
        return "\n".join(lines)

    def save_json(self, output_path: str | Path) -> Path:
        path = Path(output_path)
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(
            json.dumps(self.to_dict(), indent=2, ensure_ascii=False) + "\n",
            encoding="utf-8",
        )
        return path
