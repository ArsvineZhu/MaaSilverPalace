from __future__ import annotations

import ctypes
import json

import pytest
from maa.define import MaaWin32InputMethodEnum, MaaWin32ScreencapMethodEnum
from maa.toolkit import DesktopWindow, Toolkit

from maasp.cli import build_parser
from maasp.cli import main as cli_main
from maasp.platform.config import (
    Win32ControllerConfig,
    parse_input_method,
    parse_screencap_method,
)
from maasp.platform.controller import WindowNotFoundError, find_game_window, find_game_windows

pytestmark = pytest.mark.unit


def test_win32_controller_defaults_match_verified_settings() -> None:
    cfg = Win32ControllerConfig()
    assert cfg.class_name == "UnrealWindow"
    assert cfg.window_name_prefix == "SilverPalace"
    assert cfg.screencap_method == MaaWin32ScreencapMethodEnum.FramePool
    assert cfg.mouse_method == MaaWin32InputMethodEnum.SendMessageWithCursorPos
    assert cfg.keyboard_method == MaaWin32InputMethodEnum.SendMessageWithCursorPos
    assert cfg.screenshot_target_short_side == 720


def test_method_parsers() -> None:
    assert parse_screencap_method("framepool") == MaaWin32ScreencapMethodEnum.FramePool
    assert parse_screencap_method("PrintWindow") == MaaWin32ScreencapMethodEnum.PrintWindow
    assert parse_input_method("SendMessageWithCursorPos") == MaaWin32InputMethodEnum.SendMessageWithCursorPos
    assert parse_input_method("seize") == MaaWin32InputMethodEnum.Seize

    with pytest.raises(ValueError):
        parse_screencap_method("NotAMethod")

    with pytest.raises(ValueError):
        parse_input_method("NotAnInputMethod")


def test_find_game_windows_filters_by_class_and_prefix(monkeypatch: pytest.MonkeyPatch) -> None:
    fake_windows = [
        DesktopWindow(ctypes.c_void_p(0x1001), "Chrome_WidgetWin_1", "SilverPalace Docs"),
        DesktopWindow(ctypes.c_void_p(0x2002), "UnrealWindow", "OtherGame"),
        DesktopWindow(ctypes.c_void_p(0x3003), "UnrealWindow", "SilverPalace  "),
    ]
    monkeypatch.setattr(Toolkit, "find_desktop_windows", staticmethod(lambda: fake_windows))

    matches = find_game_windows()
    assert len(matches) == 1
    assert matches[0].window_name == "SilverPalace  "

    win = find_game_window()
    assert win.class_name == "UnrealWindow"

    with pytest.raises(WindowNotFoundError):
        find_game_window(Win32ControllerConfig(window_name_prefix="NonExistentTitle"))


def test_cli_grouped_help_and_zero_legacy_top_level_commands(capsys: pytest.CaptureFixture[str]) -> None:
    parser = build_parser()
    help_text = parser.format_help()

    assert "CORE COMMANDS" in help_text
    assert "PIPELINE & DEV COMMANDS" in help_text
    for expected in ("daily:", "game:", "task:", "probe:", "capture:", "bench:", "agent:"):
        assert expected in help_text
    for forbidden in ("gambit:", "sg:", "bench-offline:"):
        assert forbidden not in help_text

    # Reject legacy / non-layered top-level commands
    for legacy_cmd in ("gambit", "sg", "run", "analyze", "bench-offline"):
        with pytest.raises(SystemExit) as exc_info:
            parser.parse_args([legacy_cmd])
        assert exc_info.value.code == 2

    # `maasp --help` exits 0 cleanly
    with pytest.raises(SystemExit) as exc_info:
        cli_main(["--help"])
    assert exc_info.value.code == 0
    captured = capsys.readouterr().out
    assert "CORE COMMANDS" in captured
    assert "PIPELINE & DEV COMMANDS" in captured

    # `maasp daily --help` displays both daily claim flags and `minigame` subcommand
    with pytest.raises(SystemExit) as exc_info:
        cli_main(["daily", "--help"])
    assert exc_info.value.code == 0
    daily_help = capsys.readouterr().out
    assert "minigame:" in daily_help
    assert "--tasks" in daily_help
    assert "--list" in daily_help
    assert "--return-world" in daily_help


def test_cli_daily_list_and_probe_execution(
    monkeypatch: pytest.MonkeyPatch,
    capsys: pytest.CaptureFixture[str],
) -> None:
    assert cli_main(["daily", "--list"]) == 0
    list_out = capsys.readouterr().out
    for key in ("mail", "events", "estate", "todo", "pass"):
        assert key in list_out
    assert "0-stamina" in list_out

    assert cli_main(["daily", "--list", "--json"]) == 0
    list_json = json.loads(capsys.readouterr().out)
    assert [row["key"] for row in list_json] == ["mail", "estate", "todo", "pass", "events", "stamina"]
    assert [row["key"] for row in list_json if row["default_enabled"]] == [
        "mail",
        "estate",
        "todo",
        "pass",
    ]
    assert all(row["zero_stamina"] is True for row in list_json if row["default_enabled"])
    stamina_row = next(row for row in list_json if row["key"] == "stamina")
    assert stamina_row["default_enabled"] is False
    assert stamina_row["zero_stamina"] is False

    fake_windows = [
        DesktopWindow(ctypes.c_void_p(0x3003), "UnrealWindow", "SilverPalace  "),
    ]
    monkeypatch.setattr(Toolkit, "find_desktop_windows", staticmethod(lambda: fake_windows))

    assert cli_main(["probe"]) == 0
    probe_out = capsys.readouterr().out
    assert "0x3003" in probe_out
    assert "SilverPalace" in probe_out

    assert cli_main(["probe", "--json"]) == 0
    probe_json = json.loads(capsys.readouterr().out)
    assert len(probe_json) == 1
    assert probe_json[0]["class_name"] == "UnrealWindow"


def test_cli_parser_full_layered_grammar() -> None:
    parser = build_parser()

    daily_args = parser.parse_args(
        ["daily", "--tasks", "mail,todo", "--return-world", "--dry-run", "--json", "--ep", "cpu"]
    )
    assert daily_args.command == "daily"
    assert daily_args.daily_subcommand is None
    assert daily_args.tasks == "mail,todo"
    assert daily_args.return_world is True
    assert daily_args.dry_run is True
    assert daily_args.as_json is True
    assert daily_args.ep == "cpu"

    sg_run_args = parser.parse_args(
        [
            "daily",
            "minigame",
            "sg",
            "run",
            "--character",
            "05_argos",
            "--difficulty",
            "5",
            "--runs",
            "3",
            "--finale-mode",
            "finale",
            "--claim-rewards",
            "--dry-run",
            "--reorder-informants",
            "--locale",
            "zh_cn",
            "--unknown-log",
            "logs/u.jsonl",
            "--telemetry-out",
            "telemetry.json",
            "--input-method",
            "Seize",
            "--ep",
            "cpu",
            "--debug",
        ]
    )
    assert sg_run_args.command == "daily"
    assert sg_run_args.daily_subcommand == "minigame"
    assert sg_run_args.minigame == "sg"
    assert sg_run_args.sg_command == "run"
    assert sg_run_args.character == "05_argos"
    assert sg_run_args.difficulty == 5
    assert sg_run_args.runs == 3
    assert sg_run_args.finale_mode == "finale"
    assert sg_run_args.claim_rewards is True
    assert sg_run_args.dry_run is True
    assert sg_run_args.reorder_informants is True
    assert sg_run_args.locale == "zh_cn"
    assert str(sg_run_args.unknown_log).replace("\\", "/") == "logs/u.jsonl"
    assert str(sg_run_args.telemetry_out) == "telemetry.json"
    assert sg_run_args.input_method == "Seize"
    assert sg_run_args.ep == "cpu"
    assert sg_run_args.debug is True

    sg_analyze_args = parser.parse_args(
        [
            "daily",
            "minigame",
            "sg",
            "analyze",
            "docs/captures/06_match_board.png",
            "--json",
            "--locale",
            "en_us",
            "--ep",
            "cpu",
        ]
    )
    assert sg_analyze_args.sg_command == "analyze"
    assert str(sg_analyze_args.image_path).replace("\\", "/") == "docs/captures/06_match_board.png"
    assert sg_analyze_args.as_json is True
    assert sg_analyze_args.locale == "en_us"
    assert sg_analyze_args.ep == "cpu"

    assert parser.parse_args(["game", "start", "--dry-run"]).game_command == "start"
    assert parser.parse_args(["game", "home", "--dry-run"]).game_command == "home"

    goto_args = parser.parse_args(["game", "goto", "scarlet-gambit", "--dry-run"])
    assert goto_args.game_command == "goto"
    assert goto_args.target == "scarlet-gambit"
    assert goto_args.dry_run is True

    exit_args = parser.parse_args(["game", "exit", "scarlet-gambit", "--dry-run"])
    assert exit_args.game_command == "exit"
    assert exit_args.target == "scarlet-gambit"

    close_args = parser.parse_args(["game", "close", "--close-launcher", "--dry-run"])
    assert close_args.game_command == "close"
    assert close_args.close_launcher is True
    assert close_args.dry_run is True

    task_args = parser.parse_args(
        ["task", "SP_EnsureMainWorld", "--override", "{}", "--dry-run", "--ep", "cpu"]
    )
    assert task_args.command == "task"
    assert task_args.entry == "SP_EnsureMainWorld"
    assert task_args.override == "{}"
    assert task_args.dry_run is True

    probe_args = parser.parse_args(["probe", "--json"])
    assert probe_args.command == "probe"
    assert probe_args.as_json is True

    cap_args = parser.parse_args(["capture", "-o", "out.png", "--screencap", "FramePool"])
    assert cap_args.command == "capture"
    assert str(cap_args.output) == "out.png"

    bench_args = parser.parse_args(["bench", "--ep", "cpu", "--json", "-o", "bench.json"])
    assert bench_args.command == "bench"
    assert bench_args.ep == "cpu"
    assert bench_args.as_json is True
    assert str(bench_args.output) == "bench.json"

    agent_args = parser.parse_args(["agent", "socket-42"])
    assert agent_args.command == "agent"
    assert agent_args.socket_id == "socket-42"
