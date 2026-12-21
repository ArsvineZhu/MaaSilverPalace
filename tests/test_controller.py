from __future__ import annotations

import ctypes
import json

import pytest
from maa.define import MaaWin32InputMethodEnum, MaaWin32ScreencapMethodEnum
from maa.toolkit import DesktopWindow, Toolkit

from maasp.cli import build_parser
from maasp.cli import main as cli_main
from maasp.platform import (
    Win32ControllerConfig,
    WindowNotFoundError,
    find_game_window,
    find_game_windows,
    parse_input_method,
    parse_screencap_method,
)

pytestmark = pytest.mark.unit


def test_win32_controller_defaults_and_parsers() -> None:
    cfg = Win32ControllerConfig()
    assert (cfg.class_name, cfg.window_name_prefix, cfg.screenshot_target_short_side) == (
        "UnrealWindow",
        "SilverPalace",
        720,
    )
    assert cfg.screencap_method == MaaWin32ScreencapMethodEnum.FramePool
    assert cfg.mouse_method == cfg.keyboard_method == MaaWin32InputMethodEnum.SendMessageWithCursorPos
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
    assert len(matches) == 1 and matches[0].window_name == "SilverPalace  "
    assert find_game_window().class_name == "UnrealWindow"
    with pytest.raises(WindowNotFoundError):
        find_game_window(Win32ControllerConfig(window_name_prefix="NonExistentTitle"))


def test_cli_noun_verb_help_and_zero_legacy_commands(capsys: pytest.CaptureFixture[str]) -> None:
    parser = build_parser()
    help_text = parser.format_help()
    for token in ("CORE COMMANDS", "GOVERNANCE & DEV", "daily:", "game:", "minigame:", "combat:", "dev:"):
        assert token in help_text
    for forbidden in ("gambit:", "sg:", "bench-offline:"):
        assert forbidden not in help_text
    for legacy_cmd in ("gambit", "sg", "run", "analyze", "bench-offline"):
        with pytest.raises(SystemExit) as exc:
            parser.parse_args([legacy_cmd])
        assert exc.value.code == 2
    with pytest.raises(SystemExit) as exc:
        cli_main(["--help"])
    assert exc.value.code == 0 and "CORE COMMANDS" in capsys.readouterr().out


def test_cli_daily_inspect_plan_observe_and_redlines(
    monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> None:
    assert cli_main(["daily", "inspect", "--json"]) == 0
    insp = json.loads(capsys.readouterr().out)
    assert insp["ok"] is True and insp["data"]["redline_defaults"] == {
        "SG_ClaimRewards": "skip",
        "Coffee_ClaimRewards": "skip",
        "Stamina_SpendGuard": "dry_run_only",
    }
    assert cli_main(["daily", "plan", "--tasks", "mail,todo", "--return-world", "--json"]) == 0
    plan = json.loads(capsys.readouterr().out)
    assert plan["ok"] is True and plan["data"]["entries"] == [
        "SP_ClaimMail",
        "SP_ClaimTodo",
        "SP_EnsureMainWorld",
    ]
    monkeypatch.setattr(
        Toolkit,
        "find_desktop_windows",
        staticmethod(lambda: [DesktopWindow(ctypes.c_void_p(0x3003), "UnrealWindow", "SilverPalace  ")]),
    )
    assert cli_main(["game", "observe", "--json"]) == 0
    obs = json.loads(capsys.readouterr().out)
    assert (
        obs["ok"] is True
        and len(obs["data"]["windows"]) == 1
        and obs["data"]["windows"][0]["hwnd"] == "0x3003"
    )
    for argv in (
        ["minigame", "scarlet-gambit", "--claim-rewards", "--json"],
        ["minigame", "coffeehouse", "--claim-rewards", "--json"],
        ["combat", "run", "--json"],
    ):
        assert cli_main(argv) == 4 and json.loads(capsys.readouterr().out)["ok"] is False
