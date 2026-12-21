"""Unified causal diagnostics, structured errors, and rotating JSONL stream (Layer 0)."""

from __future__ import annotations

import json
import threading
import time
import uuid
from collections.abc import Generator, Mapping
from contextlib import contextmanager
from dataclasses import dataclass, field
from datetime import UTC, datetime
from enum import StrEnum
from pathlib import Path
from typing import Any


class ErrorCode(StrEnum):
    """Canonical MaaSP error taxonomy."""

    WINDOW_NOT_FOUND = "WINDOW_NOT_FOUND"
    UIPI_PERMISSION_DENIED = "UIPI_PERMISSION_DENIED"
    RESOURCE_LOAD_FAILED = "RESOURCE_LOAD_FAILED"
    CONFIG_INVALID = "CONFIG_INVALID"
    SAFETY_REDLINE_BLOCKED = "SAFETY_REDLINE_BLOCKED"
    LOADING_TTL_EXCEEDED = "LOADING_TTL_EXCEEDED"
    NAVIGATION_FAILED = "NAVIGATION_FAILED"
    SETTINGS_GUARD_FAILED = "SETTINGS_GUARD_FAILED"
    STUCK_ESCALATED = "STUCK_ESCALATED"
    CANCELLED = "CANCELLED"
    DOMAIN_EXECUTION_FAILED = "DOMAIN_EXECUTION_FAILED"


class MaaSPError(RuntimeError):
    """Structured domain/platform error carrying causal metadata."""

    def __init__(
        self,
        code: ErrorCode,
        message: str,
        *,
        uri: str | None = None,
        trace_id: str | None = None,
        recoverable: bool = False,
        next_command: str | None = None,
        details: Mapping[str, Any] | None = None,
    ) -> None:
        super().__init__(f"[{code.value}] {message}")
        self.code = code
        self.message = message
        self.uri = uri
        self.trace_id = trace_id
        self.recoverable = recoverable
        self.next_command = next_command
        self.details: dict[str, Any] = dict(details) if details is not None else {}

    @property
    def exit_code(self) -> int:
        """Return deterministic CLI exit code aligned with architecture rules."""
        if self.code in {ErrorCode.UIPI_PERMISSION_DENIED, ErrorCode.SAFETY_REDLINE_BLOCKED}:
            return 4
        if self.code in {ErrorCode.CANCELLED, ErrorCode.CONFIG_INVALID}:
            return 2
        return 1

    def to_dict(self) -> dict[str, Any]:
        """Serialize error fields into a JSON-compatible dictionary."""
        return {
            "code": self.code.value,
            "message": self.message,
            "uri": self.uri,
            "trace_id": self.trace_id,
            "recoverable": self.recoverable,
            "next_command": self.next_command,
            "exit_code": self.exit_code,
        }


def _utc_iso_now() -> str:
    return datetime.now(UTC).isoformat(timespec="milliseconds").replace("+00:00", "Z")


def _new_hex_id(length: int = 16) -> str:
    return uuid.uuid4().hex[:length]


class DiagStream:
    """Thread-safe rotating JSONL diagnostic event stream."""

    def __init__(
        self,
        path: Path | None = None,
        *,
        max_stream_bytes: int = 5_242_880,
        backup_count: int = 3,
    ) -> None:
        if max_stream_bytes <= 0:
            raise ValueError("max_stream_bytes must be positive")
        if backup_count < 0:
            raise ValueError("backup_count must be non-negative")
        self.path = path if path is not None else Path("logs/diag.jsonl")
        self.max_stream_bytes = max_stream_bytes
        self.backup_count = backup_count
        self._lock = threading.Lock()

    def _rotate_if_needed(self, incoming_bytes: int) -> None:
        if not self.path.exists():
            return
        if self.path.stat().st_size + incoming_bytes <= self.max_stream_bytes:
            return
        if self.backup_count == 0:
            self.path.unlink(missing_ok=True)
            return
        oldest = self.path.with_name(f"{self.path.name}.{self.backup_count}")
        oldest.unlink(missing_ok=True)
        for index in range(self.backup_count - 1, 0, -1):
            src = self.path.with_name(f"{self.path.name}.{index}")
            if src.exists():
                src.replace(self.path.with_name(f"{self.path.name}.{index + 1}"))
        self.path.replace(self.path.with_name(f"{self.path.name}.1"))

    def emit(
        self,
        *,
        trace_id: str,
        span_id: str,
        layer: str,
        event: str,
        elapsed_ms: float,
        fields: dict[str, Any] | None = None,
        parent_span_id: str | None = None,
    ) -> dict[str, Any]:
        """Append one structured JSONL event, rotating the file when oversized."""
        record: dict[str, Any] = {
            "ts": _utc_iso_now(),
            "elapsed_ms": round(elapsed_ms, 3),
            "trace_id": trace_id,
            "span_id": span_id,
            "layer": layer,
            "event": event,
            "fields": fields if fields is not None else {},
        }
        if parent_span_id is not None:
            record["parent_span_id"] = parent_span_id
        line = json.dumps(record, ensure_ascii=False, separators=(",", ":"), default=str) + "\n"
        encoded = line.encode("utf-8")
        with self._lock:
            self.path.parent.mkdir(parents=True, exist_ok=True)
            self._rotate_if_needed(len(encoded))
            with self.path.open("ab") as fh:
                fh.write(encoded)
        return record

    def query(self, *, trace_id: str | None = None, limit: int = 50) -> list[dict[str, Any]]:
        """Read matching recent events from the active diagnostic stream."""
        if not self.path.is_file():
            return []
        rows: list[dict[str, Any]] = []
        for raw_line in self.path.read_text(encoding="utf-8", errors="replace").splitlines():
            if not raw_line.strip():
                continue
            try:
                item = json.loads(raw_line)
            except json.JSONDecodeError:
                continue
            if isinstance(item, dict) and (trace_id is None or item.get("trace_id") == trace_id):
                rows.append(item)
        return rows[-max(1, limit) :]


@dataclass
class SpanRecord:
    """Active span handle yielded by ``TraceContext.span``."""

    span_id: str
    name: str
    layer: str
    trace_id: str
    started_mono: float
    parent_span_id: str | None = None
    fields: dict[str, Any] = field(default_factory=dict)

    @property
    def elapsed_ms(self) -> float:
        return (time.monotonic() - self.started_mono) * 1000.0


class TraceContext:
    """Carries a causal trace ID and emits span lifecycle events to a ``DiagStream``."""

    def __init__(self, stream: DiagStream | None = None, *, trace_id: str | None = None) -> None:
        self.stream = stream if stream is not None else DiagStream()
        self.trace_id = trace_id if trace_id is not None else _new_hex_id(24)
        self._origin_mono = time.monotonic()
        self._span_stack: list[str] = []

    def elapsed_ms(self) -> float:
        return (time.monotonic() - self._origin_mono) * 1000.0

    def current_span_id(self) -> str:
        return self._span_stack[-1] if self._span_stack else "root"

    def emit(self, event: str, *, layer: str = "platform", **fields: Any) -> dict[str, Any]:
        """Emit a point-in-time event attached to the active span."""
        return self.stream.emit(
            trace_id=self.trace_id,
            span_id=self.current_span_id(),
            layer=layer,
            event=event,
            elapsed_ms=self.elapsed_ms(),
            fields=fields,
        )

    @contextmanager
    def span(self, name: str, *, layer: str = "platform", **fields: Any) -> Generator[SpanRecord]:
        """Bracket an operation with start/end (or error) events in the diagnostic stream."""
        parent_id = self._span_stack[-1] if self._span_stack else None
        span_id = _new_hex_id(12)
        record = SpanRecord(
            span_id=span_id,
            name=name,
            layer=layer,
            trace_id=self.trace_id,
            started_mono=time.monotonic(),
            parent_span_id=parent_id,
            fields=dict(fields),
        )
        self._span_stack.append(span_id)
        self.stream.emit(
            trace_id=self.trace_id,
            span_id=span_id,
            parent_span_id=parent_id,
            layer=layer,
            event=f"{name}.start",
            elapsed_ms=self.elapsed_ms(),
            fields=dict(fields),
        )
        try:
            yield record
        except BaseException as exc:
            err_fields: dict[str, Any] = {
                "duration_ms": round(record.elapsed_ms, 3),
                "error_type": type(exc).__name__,
                "error": str(exc),
            }
            if isinstance(exc, MaaSPError):
                err_fields["error_code"] = exc.code.value
                err_fields["uri"] = exc.uri
            self.stream.emit(
                trace_id=self.trace_id,
                span_id=span_id,
                parent_span_id=parent_id,
                layer=layer,
                event=f"{name}.error",
                elapsed_ms=self.elapsed_ms(),
                fields=err_fields,
            )
            raise
        else:
            ok_fields = {**record.fields, "duration_ms": round(record.elapsed_ms, 3)}
            self.stream.emit(
                trace_id=self.trace_id,
                span_id=span_id,
                parent_span_id=parent_id,
                layer=layer,
                event=f"{name}.end",
                elapsed_ms=self.elapsed_ms(),
                fields=ok_fields,
            )
        finally:
            self._span_stack.pop()
