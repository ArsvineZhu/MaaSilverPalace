<!-- markdownlint-disable MD033 MD041 -->
<p align="center">
  <img alt="MaaSilverPalace Logo" src="./assets/branding/logo-512.png" width="256" height="256" />
</p>

<div align="center">

# MaaSilverPalace

Open-source automation assistant for Silver Palace — Go native runtime, non-intrusive visual interaction, and multi-server support (Official CN, Bilibili CN, and Global)

[![Website](https://img.shields.io/badge/website-maasp.arsvine.com-E85D2A)](https://maasp.arsvine.com)
[![Release](https://img.shields.io/github/v/release/ArsvineZhu/MaaSilverPalace?label=release)](https://github.com/ArsvineZhu/MaaSilverPalace/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/ArsvineZhu/MaaSilverPalace/total?label=downloads)](https://github.com/ArsvineZhu/MaaSilverPalace/releases)
[![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20macOS-blueviolet)](https://maasp.arsvine.com)
[![Runtime](https://img.shields.io/badge/runtime-Go-00ADD8)](./ARCHITECTURE_MAP.md)
[![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL--3.0-blue)](./LICENSE)
[![Stars](https://img.shields.io/github/stars/ArsvineZhu/MaaSilverPalace?style=flat)](https://github.com/ArsvineZhu/MaaSilverPalace/stargazers)

Official Site: [maasp.arsvine.com](https://maasp.arsvine.com) · Powered by [MaaFramework](https://github.com/MaaXYZ/MaaFramework) & [MXU](https://github.com/MaaXYZ/MXU)

[简体中文](./README.md) | English

</div>

> **Versioning & Distribution**: Stable releases use standard SemVer (`N.N.N`, e.g., `0.1.1`), while automated development builds use nightly tags (`<base>-nightly.<YYYYMMDD>.<4-digit>`, e.g., `0.1.0-nightly.20261225.6774`) distributed via GitHub Releases and **MirrorChyan**. Go native binaries with zero Python runtime dependency across Windows x64, Linux x64, and macOS Apple Silicon. Pure computer-vision recognition — never reads or modifies game memory. Report bugs or ideas on [Issues](https://github.com/ArsvineZhu/MaaSilverPalace/issues).

## Quick Start (Desktop GUI)

No Python installation or external runtime required:

1. Download the portable archive (offline full bundle or lightweight online bootstrapper) from [maasp.arsvine.com](https://maasp.arsvine.com) or [GitHub Releases](https://github.com/ArsvineZhu/MaaSilverPalace/releases) and extract it to a short path such as `D:\MaaSilverPalace`.
2. Launch Silver Palace in **`16:9` windowed mode** (`1280×720` or `1920×1080`; avoid fullscreen and keep the window unminimized).
3. **Run `MaaSilverPalace.exe` as Administrator** (on Windows):
   - Keep **Win32 Background** selected and pick the `SilverPalace` window (Linux PipeWire/Gamescope, macOS ScreenCaptureKit, ADB, and PlayCover controllers are also built in).
   - Select **CN (Simplified Chinese — Official & Bilibili)** or **Global (English)** resources, and pick your UI language in the left `Settings` tab.
   - Choose a preset at the top and toggle tasks on the left; **click any task name to edit its options on the right** (server channel, Trials stage, Scarlet Gambit difficulty, reward mode), then click **Start Tasks**.

## Supported Game Versions

Each framed badge marks a Silver Palace game phase supported by MaaSilverPalace.

<div align="center">
<table>
  <tr>
    <td align="center" width="176">
      <img src="./assets/branding/badges/ashley.png" alt="1.0 The Ant's Revenge - Cinderella (Ashley)" width="88" height="88" /><br />
      <strong>1.0 The Ant's Revenge</strong><br />
      <sub>Cinderella (Ashley)</sub>
    </td>
  </tr>
</table>
</div>

## Features

<p align="center">
  <img alt="MaaSilverPalace Automation Guide" src="./docs/images/feature-card-en.png" width="720" />
</p>

- **Daily Routine & New Dailies (Official CN / Bilibili / Global)**: Auto-launches the client (with Bilibili `PCGameSDK.dll` detection and daily monthly card handling), claims Event Check-ins, Mail, Estate income, Roam Todo tasks and 20–100 milestones, free Detective Pass rewards, and Milestones & Exploration. Also includes opt-in **Daily Newspaper**, **Accomplice Gifting**, and **Trade Port Exchange** across 3 ready-to-run presets (`Daily Routine`, `Minigames`, `Prologue Assist`).
- **Prologue Assist**: Chinese/English story skip and tutorial pages across desktop and mobile; Windows additionally supports grapple/ascent prompts, visual F-key interaction, and shared C3 combat assist (`Prologue Assist` preset enables Interact, Combat, and Tutorial pages by default).
- **Bounties**: Accepts board commissions, clears prerequisite combat and suspect clue-observation sub-nodes, defeats the unlocked Big Bounty, claims rewards, and returns to the Main World.
- **Hilbert Hotel**: Full roguelike loop with 3C in-place `100°` room scanning and `[F]` grapple assist, carry-element & upgrade-chain catalyst scoring with `[R]` refresh, reforge, souvenirs, supply shop heal/buy, random events, and Room 8 boss checkout settlement.
- **Scarlet Gambit**: Full strategy solver with `E_s` rollout simulation and value-driven shop solver across Difficulties I–VIII, 6 character decks, 68 declarative informants, and Scarlet Finale; claims rewards by default (with an optional Skip & Exit mode).
- **Coffeehouse**: Supports daily and peak-shift modes with `<5ms` pure-Go integral-image NCC + 2D HSV histogram matching and Heat/Milk-Foam QTE automation.
- **Trials Combat**: Covers 24 stamina stages across 5 categories plus Build Target entry; auto-detects the main carry via squad-wheel avatar matching and runs the `~15–20 Hz` Simplified-First / Classic combat kernel (strictly separating red attack warnings from yellow position bearings). Automatically applies and restores `SettingsGuard` combat assists, guarded by stamina reserves, refill-modal cancel, and the top-right `+` redline blocker.
- **Preflight Guardrails**: Automatically warns on Windows Auto-HDR tone shifts and window occlusion (ignoring click-through desktop overlays) while preventing OS sleep during active runs.

## Interface Preview

![MaaSilverPalace GUI preview](./docs/images/gui-preview-en.png)

## Feedback, PRs & Vibe Coding Policy

- **Players Welcome on Issues**: Hit a stuck screen, UI mismatch, or new event? Open an [Issue](https://github.com/ArsvineZhu/MaaSilverPalace/issues/new/choose) with a screenshot or `debug/` log — no coding background needed.
- **Contributors & Vibe Coding Welcome**: PRs for coordinate fixes, localization, and Go modules are warmly welcome. **Vibe Coding (AI-assisted coding) is explicitly welcome** — simply add a line at the end of your PR description noting the model and reasoning effort used (e.g. `Assisted by: Gemini 4 Neon (high)` or `Assisted by: GPT-6.3 Astra (medium)`). This is purely for review transparency rather than bias against AI tooling; see [CONTRIBUTING.md](./CONTRIBUTING.md). Licensed under `AGPL-3.0` (submissions involving Anthropic or Claude are not accepted).

## CLI & Engineering Documentation

- **Changelog**: [CHANGELOG.md](./CHANGELOG.md)
- **Contributing & Guardrails**: [CONTRIBUTING.md](./CONTRIBUTING.md)
- **Engineering Playbook**: [docs/playbook/PLAYBOOK.md](./docs/playbook/PLAYBOOK.md)
- **CLI & Agent Guide**: [docs/cli-and-agent.md](./docs/cli-and-agent.md)
- **Documentation Index & Architecture Map**: [docs/INDEX.md](./docs/INDEX.md) / [ARCHITECTURE_MAP.md](./ARCHITECTURE_MAP.md)
- **Contributor & Agent Rules**: [AGENTS.md](./AGENTS.md)
- **Third-Party Notices**: [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)

## License, Notice & Acknowledgements

- The source code is licensed under [AGPL-3.0](./LICENSE) (contributions involving Anthropic or Claude are not accepted); upstream components remain under their respective licenses in [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md).
- The software logo (used with authorization from [SodaCodeSave](https://github.com/SodaCodeSave)) and version badges (`assets/branding/`, `assets/locales/logo.png`) are **not** open-sourced under AGPL-3.0. All rights are reserved by the original author and all developers of MaaSilverPalace. You may not use them without prior authorization under AGPL-3.0, nor use them for any commercial purpose without authorization.
- Built on [MaaFramework](https://github.com/MaaXYZ/MaaFramework), [maa-framework-go](https://github.com/MaaXYZ/maa-framework-go), and [MXU](https://github.com/MaaXYZ/MXU).

---

[![Contributors](https://contrib.rocks/image?repo=ArsvineZhu/MaaSilverPalace&max=100)](https://github.com/ArsvineZhu/MaaSilverPalace/graphs/contributors)
