from __future__ import annotations

import json
import signal
import time
from collections.abc import Callable, Mapping
from pathlib import Path
from typing import Any, Protocol

import numpy as np
from maa.context import Context
from maa.controller import Controller
from maa.custom_action import CustomAction
from maa.custom_recognition import CustomRecognition
from maa.define import Rect, TaskDetail
from maa.job import TaskJob
from maa.resource import Resource
from maa.tasker import Tasker
from maa.toolkit import Toolkit

from .config import RuntimeConfig
from .telemetry import RunTelemetry


class ResourceLoadError(RuntimeError):
    """Raised when MaaFramework fails to load a resource bundle or model."""


class ComponentRegistryTarget(Protocol):
    """Duck-typed protocol satisfied by BOTH `maa.resource.Resource` and `maa.agent.AgentServer`.

    NOTE: Never import `maa.agent.agent_server` inside this module because importing it switches
    the underlying MaaFramework C library to AgentServer mode (disabling local `Resource()`).
    """

    def register_custom_recognition(self, name: str, recognition: CustomRecognition) -> bool: ...

    def register_custom_action(self, name: str, action: CustomAction) -> bool: ...


ComponentRegistrar = Callable[
    [ComponentRegistryTarget],
    tuple[dict[str, CustomRecognition], dict[str, CustomAction]],
]


class PlatformCustomAction(CustomAction):
    """Layer 0 domain-agnostic helpers for MaaFramework 6.0 CustomAction subclasses."""

    @staticmethod
    def parse_param(raw_param: str) -> dict[str, Any]:
        """Decode MaaFramework custom_action_param JSON string into a dict."""
        if not raw_param:
            return {}
        try:
            parsed = json.loads(raw_param)
        except json.JSONDecodeError:
            return {"raw": raw_param}
        return parsed if isinstance(parsed, dict) else {"value": parsed}

    @classmethod
    def merged_params(cls, context: Context, argv: CustomAction.RunArg) -> dict[str, Any]:
        """Merge node `attach` metadata (PI v2 options) with explicit `custom_action_param`."""
        merged: dict[str, Any] = {}
        try:
            node_data = context.get_node_data(argv.node_name)
            if isinstance(node_data, Mapping):
                attach = node_data.get("attach")
                if isinstance(attach, Mapping):
                    merged.update(attach)
        except Exception:
            pass
        merged.update(cls.parse_param(argv.custom_action_param))
        return merged

    @staticmethod
    def param_float(params: Mapping[str, Any], key: str, default: float) -> float:
        raw = params.get(key)
        if isinstance(raw, (int, float)):
            return float(raw)
        if isinstance(raw, str):
            try:
                return float(raw)
            except ValueError:
                return default
        return default

    @staticmethod
    def param_int(params: Mapping[str, Any], key: str, default: int) -> int:
        raw = params.get(key)
        if isinstance(raw, bool):
            return default
        if isinstance(raw, int):
            return raw
        if isinstance(raw, float):
            return int(raw)
        if isinstance(raw, str):
            try:
                return int(raw)
            except ValueError:
                return default
        return default

    @staticmethod
    def rect_center(box: Rect) -> tuple[int, int]:
        return (int(box.x + box.w // 2), int(box.y + box.h // 2))

    @staticmethod
    def click(context: Context, x: int, y: int) -> bool:
        return context.tasker.controller.post_click(int(x), int(y)).wait().succeeded

    @staticmethod
    def click_key(context: Context, keycode: int) -> bool:
        return context.tasker.controller.post_click_key(int(keycode)).wait().succeeded

    @staticmethod
    def capture(context: Context) -> np.ndarray | None:
        job = context.tasker.controller.post_screencap().wait()
        if not job.succeeded:
            return None
        return job.get()

    @staticmethod
    def sleep_cancellable(context: Context, duration_s: float, *, step_s: float = 0.05) -> bool:
        """Sleep up to duration_s, returning False early if the MaaFramework Tasker is stopping."""
        if duration_s <= 0:
            return not context.tasker.stopping
        deadline = time.monotonic() + duration_s
        while time.monotonic() < deadline:
            if context.tasker.stopping:
                return False
            time.sleep(min(step_s, max(0.0, deadline - time.monotonic())))
        return not context.tasker.stopping

    @classmethod
    def poll_until(
        cls,
        context: Context,
        predicate: Callable[[], bool],
        *,
        timeout_s: float,
        interval_s: float = 0.35,
    ) -> bool:
        """Poll predicate until True, timeout expires, or Tasker is stopping."""
        deadline = time.monotonic() + max(0.0, timeout_s)
        while True:
            if context.tasker.stopping:
                return False
            if predicate():
                return True
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                return False
            if not cls.sleep_cancellable(context, min(interval_s, remaining)):
                return False


def init_maa_options(config: RuntimeConfig) -> bool:
    """Initialize global MaaFramework Toolkit options and Tasker runtime settings."""
    user_dir = Path(config.user_dir)
    user_dir.mkdir(parents=True, exist_ok=True)
    default_options = {
        "logging": True,
        "save_draw": config.save_draw,
        "save_on_error": config.save_on_error,
        "stdout_level": int(config.stdout_level),
    }
    ok = Toolkit.init_option(user_dir, default_options)
    Tasker.set_debug_mode(config.debug_mode)
    Tasker.set_save_draw(config.save_draw)
    Tasker.set_save_on_error(config.save_on_error)
    Tasker.set_stdout_level(config.stdout_level)
    return ok


def configure_inference_provider(resource: Resource, provider: str = "auto", device_id: int = -1) -> bool:
    """Configure ONNX/inference execution provider on a MaaFramework Resource before loading."""
    normalized = provider.strip().lower()
    if normalized == "auto":
        return resource.use_auto_ep()
    if normalized == "cpu":
        return resource.use_cpu()
    if normalized == "directml":
        return resource.use_directml(device_id)
    if normalized == "webgpu":
        return resource.use_webgpu(device_id)
    raise ValueError(f"Unsupported inference provider {provider!r}. Expected auto, cpu, directml, or webgpu.")


def _is_controller_connected(controller: Controller) -> bool:
    """Safely check C-level MaaControllerConnected even for CustomController subclasses."""
    return bool(Controller.connected.__get__(controller, Controller))


class MaaSPRuntime:
    """Layer 0 MaaFramework 6.0 Resource, component registration, telemetry, and Tasker lifecycle manager."""

    def __init__(
        self,
        controller: Controller,
        config: RuntimeConfig | None = None,
        *,
        telemetry: RunTelemetry | None = None,
        recognizers: Mapping[str, CustomRecognition] | None = None,
        actions: Mapping[str, CustomAction] | None = None,
        registrar: ComponentRegistrar | None = None,
    ) -> None:
        self.config = config or RuntimeConfig()
        self.controller = controller
        self.telemetry = telemetry or RunTelemetry()
        self._extra_recognizers = dict(recognizers) if recognizers else {}
        self._extra_actions = dict(actions) if actions else {}
        self._registrar = registrar

        self.resource: Resource | None = None
        self.tasker: Tasker | None = None
        self.recognizers: dict[str, CustomRecognition] = {}
        self.actions: dict[str, CustomAction] = {}
        self._initialized = False

    def initialize(self) -> MaaSPRuntime:
        """Initialize MaaToolkit options, load resource bundle(s), register components, and bind Tasker."""
        if self._initialized:
            return self

        init_maa_options(self.config)

        resource = Resource()
        configure_inference_provider(
            resource,
            provider=self.config.inference_provider,
            device_id=self.config.inference_device_id,
        )

        bundle_paths = [Path(self.config.resource_dir), *(Path(p) for p in self.config.resource_overlays)]
        for bundle_dir in bundle_paths:
            if not bundle_dir.exists():
                raise ResourceLoadError(f"Resource directory does not exist: {bundle_dir}")
            load_job = resource.post_bundle(bundle_dir).wait()
            if not load_job.succeeded or not resource.loaded:
                detail = resource.get_load_detail(load_job.job_id)
                raise ResourceLoadError(f"Failed to load resource bundle from {bundle_dir}: {detail}")

        reg_recos: dict[str, CustomRecognition] = {}
        reg_acts: dict[str, CustomAction] = {}
        if self._registrar is not None:
            r_map, a_map = self._registrar(resource)
            reg_recos.update(r_map)
            reg_acts.update(a_map)

        for name, recognizer in self._extra_recognizers.items():
            if not resource.register_custom_recognition(name, recognizer):
                raise RuntimeError(f"Failed to register custom recognition {name!r}.")
            reg_recos[name] = recognizer

        for name, action in self._extra_actions.items():
            if not resource.register_custom_action(name, action):
                raise RuntimeError(f"Failed to register custom action {name!r}.")
            reg_acts[name] = action

        self.recognizers = reg_recos
        self.actions = reg_acts

        if not _is_controller_connected(self.controller):
            conn_job = self.controller.post_connection().wait()
            if not conn_job.succeeded:
                raise RuntimeError("Failed to connect MaaFramework controller.")

        tasker = Tasker()
        if not tasker.bind(resource, self.controller) or not tasker.inited:
            raise RuntimeError("Failed to bind Resource and Controller to MaaFramework Tasker.")

        self.resource = resource
        self.tasker = tasker
        self._initialized = True
        return self

    @property
    def inited(self) -> bool:
        return self._initialized and self.tasker is not None and self.tasker.inited

    def post_task(
        self,
        entry: str,
        pipeline_override: dict[str, Any] | None = None,
    ) -> TaskJob:
        """Start a pipeline task asynchronously on the bound Tasker."""
        if not self.inited or self.tasker is None:
            raise RuntimeError("Runtime is not initialized. Call initialize() first.")
        return self.tasker.post_task(entry, pipeline_override or {})

    def run_task(
        self,
        entry: str,
        pipeline_override: dict[str, Any] | None = None,
    ) -> TaskDetail | None:
        """Execute a pipeline task synchronously and return its TaskDetail."""
        job = self.post_task(entry, pipeline_override)
        job.wait()
        detail = job.get()
        if detail is not None:
            self.telemetry.total_nodes = max(
                self.telemetry.total_nodes,
                len(detail.node_id_list),
            )
        self.telemetry.mark_finished()
        return detail

    def stop(self) -> bool:
        """Request clean cancellation of any running Tasker task and release controller activity."""
        stopped = True
        if self.tasker is not None and (self.tasker.running or self.tasker.stopping):
            stopped = self.tasker.post_stop().wait().succeeded
        if _is_controller_connected(self.controller):
            self.controller.post_inactive().wait()
        return stopped

    def close(self) -> None:
        """Stop active work and release references cleanly."""
        try:
            self.stop()
        finally:
            self._initialized = False

    def __enter__(self) -> MaaSPRuntime:
        return self.initialize()

    def __exit__(self, exc_type: Any, exc: Any, tb: Any) -> None:
        self.close()


def install_signal_cancel_handlers(runtime: MaaSPRuntime) -> dict[int, Any]:
    """Install SIGINT/SIGTERM handlers that cleanly stop the MaaFramework Tasker."""
    previous: dict[int, Any] = {}

    def _handle_signal(signum: int, _frame: Any) -> None:
        runtime.stop()

    for sig in (signal.SIGINT, signal.SIGTERM):
        try:
            previous[sig] = signal.getsignal(sig)
            signal.signal(sig, _handle_signal)
        except ValueError, OSError:
            continue
    return previous


def restore_signal_handlers(previous: Mapping[int, Any]) -> None:
    """Restore signal handlers previously captured by install_signal_cancel_handlers."""
    for sig, handler in previous.items():
        try:
            signal.signal(sig, handler)
        except ValueError, OSError:
            continue
