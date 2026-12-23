<!-- markdownlint-disable MD033 MD041 -->
<p align="center">
  <img alt="MaaSilverPalace Logo" src="./assets/branding/logo-512.png" width="256" height="256" />
</p>

<div align="center">

# MaaSilverPalace

Open-source automation assistant for Silver Palace — pure-Go native runtime (`CGO_ENABLED=0`), non-intrusive visual interaction, and multi-server support (Official CN, Bilibili CN, and Global)

[![Website](https://img.shields.io/badge/website-maasp.arsvine.com-E85D2A)](https://maasp.arsvine.com)
[![Release](https://img.shields.io/github/v/release/ArsvineZhu/MaaSilverPalace?label=release)](https://github.com/ArsvineZhu/MaaSilverPalace/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/ArsvineZhu/MaaSilverPalace/total?label=downloads)](https://github.com/ArsvineZhu/MaaSilverPalace/releases)
[![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20macOS-blueviolet)](https://maasp.arsvine.com)
[![Runtime](https://img.shields.io/badge/runtime-Pure%20Go%20(Zero%20Python)-00ADD8)](./ARCHITECTURE_MAP.md)
[![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL--3.0-blue)](./LICENSE)
[![Stars](https://img.shields.io/github/stars/ArsvineZhu/MaaSilverPalace?style=flat)](https://github.com/ArsvineZhu/MaaSilverPalace/stargazers)

Official Site: [maasp.arsvine.com](https://maasp.arsvine.com) · Powered by [MaaFramework](https://github.com/MaaXYZ/MaaFramework) & [MXU](https://github.com/MaaXYZ/MXU)

[简体中文](./README.md) | English

</div>

> **Rolling Development Notice**: During rapid iteration, builds use short tags (`0.1.0-dev.<YYMMDD>.<NN>`, UTC+8 date + daily sequence) and ship as **pure-Go native binaries with zero Python runtime dependency** across Windows x64, Linux x64, and macOS Apple Silicon. Pure computer-vision recognition — never reads or modifies game memory. Report bugs or ideas on [Issues](https://github.com/ArsvineZhu/MaaSilverPalace/issues).

## Quick Start (Desktop GUI)

No Python installation or external runtime required:

1. Download the portable archive (offline full bundle or lightweight online bootstrapper) from [maasp.arsvine.com](https://maasp.arsvine.com) or [GitHub Releases](https://github.com/ArsvineZhu/MaaSilverPalace/releases) and extract it to a short path such as `D:\MaaSilverPalace`.
2. Launch Silver Palace in **`16:9` windowed mode** (`1280×720` or `1920×1080`; avoid fullscreen and keep the window unminimized).
3. **Run `MaaSilverPalace.exe` as Administrator** (on Windows):
   - Keep **Win32 Background (Recommended)** selected and pick the `SilverPalace` window (Linux PipeWire/Gamescope, macOS ScreenCaptureKit, ADB, and PlayCover controllers are also built in).
   - Select **CN (Simplified Chinese — Official & Bilibili)** or **Global (English)** resources, and pick your UI language in the left `Settings` tab.
   - Choose a preset at the top and toggle tasks on the left; **click any task name to edit its options on the right** (server channel, Trials stage, Scarlet Gambit difficulty, reward mode), then click **Start Tasks**.

## Features

<p align="center">
  <img alt="MaaSilverPalace Automation Guide" src="./docs/images/feature-card-en.png" width="720" />
</p>

- **Daily Routine (Official CN / Bilibili / Global)**: Auto-launches the client (with Bilibili `PCGameSDK.dll` detection and daily monthly card handling), claims Mail, Estate income, Roam Todo tasks and 20–100 milestones, and free Detective Pass rewards across 4 presets (`Daily Routine`, `Quick Collect`, `Combat & Roguelike`, `Scarlet Gambit`).
- **Bounties**: Accepts board commissions, clears prerequisite combat and suspect clue-observation sub-nodes, defeats the Big Bounty, claims rewards, and returns to the Main World.
- **Hilbert Hotel**: Checks in, clears rooms via the 25 Hz simplified combat kernel, evaluates catalysts and courtesy cards, advances through doors, and saves progress cleanly.
- **Scarlet Gambit**: Full strategy solver covering Difficulties I–VIII, 6 character decks, 68 declarative informants, and Scarlet Finale; claims rewards by default (with an optional Skip & Exit mode).
- **Coffeehouse**: `<5ms` pure-Go integral-image NCC + 2D HSV histogram matching with Heat and Milk-Foam QTE automation.
- **Trials Combat**: Covers 24 stamina stages across 5 categories; automatically enables Simplified Mode and North-up Minimap via `SettingsGuard` and restores user settings on exit, guarded by the top-right `+` redline blocker.
- **Preflight Guardrails**: Automatically warns on Windows Auto-HDR tone shifts and window occlusion (ignoring click-through desktop overlays) while preventing OS sleep during active runs.

## Interface Preview

![MaaSilverPalace GUI preview](./docs/images/gui-preview-en.png)

## Feedback, PRs & Vibe Coding Policy

- **Players Welcome on Issues**: Hit a stuck screen, UI mismatch, or new event? Open an [Issue](https://github.com/ArsvineZhu/MaaSilverPalace/issues/new/choose) with a screenshot or `debug/` log — no coding background needed.
- **Contributors & Vibe Coding Welcome**: PRs for coordinate fixes, localization, and Go modules are warmly welcome. **Vibe Coding (AI-assisted coding) is explicitly welcome** — simply add a line at the end of your PR description noting the model and reasoning effort used (e.g. `Assisted by: Gemini 2.5 Pro (high)` or `Assisted by: GPT-5 (medium)`). This is purely for review transparency rather than bias against AI tooling; see [CONTRIBUTING.md](./CONTRIBUTING.md). Licensed under `AGPL-3.0` (submissions involving Anthropic or Claude are not accepted).

## CLI & Engineering Documentation

- **Changelog**: [CHANGELOG.md](./CHANGELOG.md)
- **Contributing & Guardrails**: [CONTRIBUTING.md](./CONTRIBUTING.md)
- **Engineering Playbook**: [docs/playbook/PLAYBOOK.md](./docs/playbook/PLAYBOOK.md)
- **CLI & Agent Guide**: [docs/cli-and-agent.md](./docs/cli-and-agent.md)
- **Documentation Index & Architecture Map**: [docs/INDEX.md](./docs/INDEX.md) / [ARCHITECTURE_MAP.md](./ARCHITECTURE_MAP.md)
- **Contributor & Agent Rules**: [AGENTS.md](./AGENTS.md)
- **Third-Party Notices**: [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)

## License & Acknowledgements

Licensed under [AGPL-3.0](./LICENSE) (contributions involving Anthropic or Claude are not accepted); upstream components remain under their respective licenses in [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md). Built on [MaaFramework](https://github.com/MaaXYZ/MaaFramework), [maa-framework-go](https://github.com/MaaXYZ/maa-framework-go), and [MXU](https://github.com/MaaXYZ/MXU).

[![Contributors](https://contrib.rocks/image?repo=ArsvineZhu/MaaSilverPalace&max=100)](https://github.com/ArsvineZhu/MaaSilverPalace/graphs/contributors)
