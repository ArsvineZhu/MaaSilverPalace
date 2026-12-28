<!-- markdownlint-disable MD033 MD041 -->
<p align="center">
  <img alt="MaaSilverPalace Logo" src="./assets/branding/logo-512.png" width="220" height="220" />
</p>

<div align="center">

# MaaSilverPalace

Free open-source automation assistant for Silver Palace — unzip and run dailies, minigames, combat, and story assist

[![Release](https://img.shields.io/github/v/release/ArsvineZhu/MaaSilverPalace?label=release)](https://github.com/ArsvineZhu/MaaSilverPalace/releases/latest)
[![MirrorChyan](https://img.shields.io/badge/MirrorChyan-Fast%20Updates-5B6CF9)](https://mirrorchyan.com/en/projects?rid=MaaSilverPalace)
[![Downloads](https://img.shields.io/github/downloads/ArsvineZhu/MaaSilverPalace/total?label=downloads)](https://github.com/ArsvineZhu/MaaSilverPalace/releases)
[![QQ Group](https://img.shields.io/badge/QQ%20Group-1125166753-12B7F5)](https://github.com/ArsvineZhu/MaaSilverPalace/issues)
[![Platform](https://img.shields.io/badge/platform-Win%20%7C%20Linux%20%7C%20macOS%20%7C%20ADB-blueviolet)](https://github.com/ArsvineZhu/MaaSilverPalace/releases)
[![Website](https://img.shields.io/badge/website-maasp.arsvine.com-E85D2A)](https://maasp.arsvine.com)
[![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL--3.0-blue)](./LICENSE)
[![Stars](https://img.shields.io/github/stars/ArsvineZhu/MaaSilverPalace?style=flat)](https://github.com/ArsvineZhu/MaaSilverPalace/stargazers)

**[GitHub Releases](https://github.com/ArsvineZhu/MaaSilverPalace/releases)** · **[MirrorChyan](https://mirrorchyan.com/en/projects?rid=MaaSilverPalace)** · **[Website](https://maasp.arsvine.com)**

[简体中文](./README.md) | English

</div>

> **Works on Official CN, Bilibili CN, and Global**. Download, unzip, and run — handles dailies, Scarlet Gambit card solver, Coffeehouse, Trials stamina farming, Bounties, Hilbert Hotel, and Prologue story/combat assist on your schedule. Visual recognition only: never touches game memory, top-ups, or gacha.

> [!IMPORTANT]
> Before using MaaSP, please read the [User Agreement (Chinese)](./TERMS_OF_SERVICE.md) for account risks, community conduct, and third-party service responsibilities.

---

## Download

Extract to a short path (such as `D:\MaaSilverPalace`) and run:

| Channel                                                                       | Package                  | Notes                                                                              |
| :---------------------------------------------------------------------------- | :----------------------- | :--------------------------------------------------------------------------------- |
| **[GitHub Releases](https://github.com/ArsvineZhu/MaaSilverPalace/releases)** | Online & Full Offline    | Free direct download, no CDK required; ~6 MB online bundle or full offline archive |
| **[MirrorChyan](https://mirrorchyan.com/en/projects?rid=MaaSilverPalace)**    | Win / Linux / macOS Full | **MirrorChyan CDK required**; high-speed mirror with one-click in-app updates      |

> [!TIP]
> **Community QQ Group: `1125166753`** — Drop a screenshot or `debug/` log in the group or [GitHub Issues](https://github.com/ArsvineZhu/MaaSilverPalace/issues) for fast help.

---

## Features & Status

Includes 3 ready-to-run presets (**Daily Routine** / **Minigames** / **Prologue Assist**) with individual toggles and reserve limits for stamina, Free Time, and Silver Coins:

| Module                               | What It Does                                                                                                                                                                                                                     |    Status     |
| :----------------------------------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | :-----------: |
| **Start & Core Dailies**             | Launches or attaches to Official, Bilibili, and Global clients, pauses for Bilibili QR login, claims monthly card, event check-ins, mail, estate, Roam Todo 20–100, free Detective Pass, milestones, and closes the game cleanly | Live Verified |
| **Newspaper · Gifting · Trade Port** | Fills Daily Newspaper for free Silver, gifts liked items to accomplices, and buys whitelisted Silver items in Trade Port (off by default, with balance floor)                                                                    | Live Verified |
| **Scarlet Gambit**                   | Full card play & shop solver across Difficulties I–VIII, 6 character decks, and Finale; supports **Auto MAX** and **all-character progression**, with optional Skip Rewards                                                      | Live Verified |
| **Coffeehouse**                      | Supports **Daily Business** (Auto MAX unlocked stage) and **Peak Mode** with automatic serving, Heat/Foam QTE, and optional Skip Rewards                                                                                         | Live Verified |
| **Trials Combat**                    | Covers all 24 stamina stages plus Build Target; simplified combat, stamina reserve floor, 2x-to-1x fallback, and restores in-game settings on exit                                                                               | Live Verified |
| **Bounties**                         | Takes notice-board posters, clears combat and clue-observation sub-nodes, defeats the Big Bounty, and claims rewards                                                                                                             | Live Verified |
| **Prologue Assist**                  | Bilingual CN/EN story skip and tutorial turning (desktop & mobile), plus Windows grapple, F-key interaction, and combat assist                                                                                                   | Live Verified |
| **Hilbert Hotel**                    | Zero-stamina roguelike: enters directly, clears rooms, drafts catalysts & courtesy cards, and exits via Save Progress after hitting target rooms                                                                                 |   Iterating   |

---

## Interface Preview

![MaaSilverPalace GUI preview](./docs/images/gui-preview-en.png)

<table>
  <tr>
    <td align="center" width="33%">
      <img src="./docs/images/showcase-sg.png" alt="Scarlet Gambit live gameplay" /><br />
      <sub><strong>Scarlet Gambit</strong> Card solver &amp; shop draft</sub>
    </td>
    <td align="center" width="33%">
      <img src="./docs/images/showcase-coffee.png" alt="Coffeehouse live gameplay" /><br />
      <sub><strong>Coffeehouse</strong> Auto serving, heat &amp; foam QTE</sub>
    </td>
    <td align="center" width="33%">
      <img src="./docs/images/showcase-combat.png" alt="Trials 3D combat live gameplay" /><br />
      <sub><strong>Trials Combat</strong> Simplified 3D battle &amp; rewards</sub>
    </td>
  </tr>
</table>

---

## Quick Start

1. **Windowed 16:9**: Set Silver Palace to **`16:9` windowed mode** (`1280×720` or `1920×1080`), keep it unminimized, and turn off Windows Auto-HDR.
2. **Run as Administrator**: Start `MaaSilverPalace.exe` as Administrator on Windows; keep **Win32 Background** selected and pick the `SilverPalace` window (Linux, macOS, ADB, and PlayCover are also supported).
3. **Pick a Preset & Go**:
   - Choose `Daily Routine`, `Minigames`, or `Prologue Assist` at the top, and click any task name to tune its toggles and options;
   - Set server channel, monthly card, and shared 3D combat preferences under **Settings → Task Settings**;
   - Click **Start Tasks** — login prompts, safety alerts, and completion send clear popups or desktop notifications.

---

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

---

## FAQ & Disclaimer

- **Will it spend paid currency, pull gacha, or burn refill items?** No. Top-ups, Philosopher's Stone, bundles, and gacha screens are semantically intercepted and exited immediately by `Scene_RedlineGuard`; stamina and Free Time refills are off by default and only use owned bag items when enabled.
- **Can I use my PC while it runs?** Menus, dailies, Scarlet Gambit, and Coffeehouse run in the background; 3D combat briefly focuses the game window and returns focus afterward.
- **Disclaimer**: Visual recognition and simulated input only — never reads or modifies game memory and is not affiliated with Silver Palace.

## Feedback & Contributing

- **Players**: Open an [Issue](https://github.com/ArsvineZhu/MaaSilverPalace/issues/new/choose) with a screenshot or `debug/` log if anything gets stuck.
- **Contributors**: Active development lives on the **`dev`** branch — please target all feature/fix PRs to `base: dev` (AI-assisted / Vibe Coding welcome; note the model and reasoning effort at the end of your PR description, e.g. `Assisted by: Gemini 4 Neon (high)`). Licensed under `AGPL-3.0` (submissions involving Anthropic or Claude are not accepted).

<details>
<summary><strong>Developer & Engineering Docs (expand)</strong></summary>

- **Changelog & Contributing**: [CHANGELOG.md](./CHANGELOG.md) · [CONTRIBUTING.md](./CONTRIBUTING.md)
- **Modular UI Topology (Ariadne)**: [docs/domains/topology/README.md](./docs/domains/topology/README.md)
- **Tooling, MSE & CLI**: [docs/development/tooling.md](./docs/development/tooling.md) · [docs/development/cli-and-agent.md](./docs/development/cli-and-agent.md)
- **Architecture & Playbook**: [docs/architecture/design-decisions.md](./docs/architecture/design-decisions.md) · [docs/development/playbook.md](./docs/development/playbook.md) · [docs/README.md](./docs/README.md)
- **Rules & Notices**: [AGENTS.md](./AGENTS.md) · [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)

</details>

## License & Acknowledgements

- The source code is licensed under [AGPL-3.0](./LICENSE) (contributions involving Anthropic or Claude are not accepted); upstream licenses are listed in [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md).
- The software logo (used with authorization from [SodaCodeSave](https://github.com/SodaCodeSave)) and version badges (`assets/branding/`, `assets/locales/logo.png`) are **not** open-sourced under AGPL-3.0. All rights are reserved by the original author and all developers of MaaSilverPalace. You may not use them without prior authorization under AGPL-3.0, nor use them for any commercial purpose without authorization.
- Built on [MaaFramework](https://github.com/MaaXYZ/MaaFramework), [maa-framework-go](https://github.com/MaaXYZ/maa-framework-go), and [MXU](https://github.com/MaaXYZ/MXU).

---

[![Contributors](https://contrib.rocks/image?repo=ArsvineZhu/MaaSilverPalace&max=100)](https://github.com/ArsvineZhu/MaaSilverPalace/graphs/contributors)
