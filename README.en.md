<!-- markdownlint-disable MD033 MD041 -->
<p align="center">
  <img alt="MaaSilverPalace Logo" src="./assets/branding/logo-512.png" width="256" height="256" />
</p>

<div align="center">

# MaaSilverPalace

Open-source automation assistant for Silver Palace, built on image recognition and non-intrusive background control

[![Website](https://img.shields.io/badge/website-maasp.arsvine.com-E85D2A)](https://maasp.arsvine.com)
[![Release](https://img.shields.io/github/v/release/ArsvineZhu/MaaSilverPalace?label=release)](https://github.com/ArsvineZhu/MaaSilverPalace/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/ArsvineZhu/MaaSilverPalace/total?label=downloads)](https://github.com/ArsvineZhu/MaaSilverPalace/releases)
[![Platform](https://img.shields.io/badge/platform-Windows%20x64-blueviolet)](https://maasp.arsvine.com)
[![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL--3.0-blue)](./LICENSE)
[![Stars](https://img.shields.io/github/stars/ArsvineZhu/MaaSilverPalace?style=flat)](https://github.com/ArsvineZhu/MaaSilverPalace/stargazers)

Official Site: [maasp.arsvine.com](https://maasp.arsvine.com) · Powered by [MaaFramework](https://github.com/MaaXYZ/MaaFramework) & [MXU](https://github.com/MaaXYZ/MXU)

[简体中文](./README.md) | English

</div>

> **Experimental Release Notice**: Releases use fine-grained build-stamp versions (`YYYYMMDD.HHMM-<sha7>`, e.g. `20261222.2355-a43c906` — UTC+8 date, minute, and short commit hash) during active development and ship as a portable Windows x64 GUI bundle. Report bugs or ideas on [Issues](https://github.com/ArsvineZhu/MaaSilverPalace/issues).

## Quick Start (Windows GUI)

No Python installation or developer tooling required:

1. Download the portable archive (full bundle or slim online bootstrapper) from [maasp.arsvine.com](https://maasp.arsvine.com) or [GitHub Releases](https://github.com/ArsvineZhu/MaaSilverPalace/releases/latest) and extract it to a short path such as `D:\MaaSilverPalace`.
2. Launch Silver Palace in 16:9 windowed mode (`1280×720` or `1920×1080`) and keep the window unminimized.
3. **Run `MaaSilverPalace.exe` as Administrator**:
   - Keep **Win32 Background (Recommended)** selected, pick the `SilverPalace` window (click Refresh if needed).
   - Select **CN (Simplified Chinese)** or **Global (English)** resources, and switch the UI language in the left `Settings` panel.
   - Check the tasks you want and click **Start Tasks**.

## Features

<p align="center">
  <img alt="MaaSilverPalace Automation Guide" src="./docs/images/feature-card-en.png" width="720" />
</p>

- **Daily Routine**: Start Game (with daily monthly card popup), Claim Mail, Estate income, Roam Todo tasks and 20-100 milestones, and free Detective Pass rewards, with drag-and-drop ordering and 4 presets (`Daily Routine`, `Quick Collect`, `Combat & Roguelike`, `Scarlet Gambit`).
- **Bounties**: Navigates the bounty board, clears prerequisite sub-nodes (both combat and suspect clue-observation minigames), defeats the Big Bounty, claims rewards, and returns to the Main World.
- **Hilbert Hotel**: Checks in, clears rooms with fast simplified combat, picks catalysts and courtesy cards, advances through doors, saves progress, and returns cleanly.
- **Scarlet Gambit**: Full strategy solver covering Difficulties I-VIII, 6 character decks, and Scarlet Finale; claims rewards by default (with an optional Skip & Exit mode for roaming activity).
- **Coffeehouse**: High-speed template-based order serving that claims rewards and returns to the Main World (also supports Skip & Exit).
- **Trials Combat**: Covers 24 stamina stages across 5 categories; switches to Simplified Mode and North-up Minimap before combat and restores them on exit.
- **Limited Event Check-ins**: Separate toggles for rotating event sign-in tabs.

## Interface Preview

![MaaSilverPalace GUI preview](./docs/images/gui-preview-en.png)

## Notes & FAQ

- **Administrator Rights**: Required by Windows UIPI so background input can reach the elevated Silver Palace game window.
- **Resolution & Window State**: Supports 16:9 windowed modes (`1280×720`, `1920×1080`, etc.) with automatic coordinate projection. Do not minimize the game window while tasks run.
- **Background vs 3D Combat**: Menus, claims, and minigames run via Win32 background window messages (which still send cursor messages to the game window, so running while idle is recommended). 3D combat and camera alignment briefly acquire foreground focus and clear `TOPMOST` on exit.
- **Presets & Task Toggles**: Four presets (`Daily Routine`, `Quick Collect`, `Combat & Roguelike`, `Scarlet Gambit`) all expose the complete 12-task list so you can enable or disable any module directly. Scarlet Gambit and Coffeehouse claim rewards by default and offer a Skip & Exit option when farming roaming activity only.
- **Antivirus False Positives**: The archive bundles an embedded Python runtime, MaaFramework binaries, and MXU. Add the extracted directory to your antivirus exclusion list if flagged.

## Contributing & Feedback

- **Player Feedback**: Report issues, recognition mismatches, or new event requests on [Issues](https://github.com/ArsvineZhu/MaaSilverPalace/issues/new/choose) with screenshots or `debug/maafw.log` if available.
- **Contributions**: PRs for coordinate fixes, localization, and new modules are welcome. Vibe Coding is welcome with model/effort disclosure in the PR description; see [CONTRIBUTING.md](./CONTRIBUTING.md). The project is licensed under `AGPL-3.0`; submissions involving Anthropic or Claude are not accepted.

## CLI & Developer Documentation

The desktop GUI is the primary entrypoint for players. The `maasp` CLI targets automation agents, offline diagnostics, and contributors:

- **Contributing Guide**: [CONTRIBUTING.md](./CONTRIBUTING.md)

- **CLI & Agent Guide**: [docs/cli-and-agent.md](./docs/cli-and-agent.md)
- **Documentation Index**: [docs/INDEX.md](./docs/INDEX.md)
- **Repository & Layer Map**: [INDEX.md](./INDEX.md) / [ARCHITECTURE_MAP.md](./ARCHITECTURE_MAP.md)
- **Contributor & Agent Rules**: [AGENTS.md](./AGENTS.md)
- **Third-Party Notices**: [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)

## License

This project is licensed under [AGPL-3.0](./LICENSE). Contributions involving Anthropic or Claude are not accepted. Upstream third-party components remain under their respective licenses as listed in [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md).

## Acknowledgements

- [MaaFramework](https://github.com/MaaXYZ/MaaFramework) — image-recognition automation framework
- [MXU](https://github.com/MaaXYZ/MXU) — universal PI v2 desktop GUI client
- Additional upstream notices are listed in [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)

[![Contributors](https://contrib.rocks/image?repo=ArsvineZhu/MaaSilverPalace&max=100)](https://github.com/ArsvineZhu/MaaSilverPalace/graphs/contributors)
