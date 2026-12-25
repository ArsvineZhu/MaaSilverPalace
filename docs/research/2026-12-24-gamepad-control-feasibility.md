# Virtual Gamepad (`MaaGamepadController` + `ViGEmBus`) Feasibility Report — Silver Palace

> **当前适用范围声明**：实机稳定性迭代后，**实时战斗已明确切回前台键鼠方案**；本报告保留的 `ViGEmBus` 虚拟手柄实机测试数据**当前仅限非战斗 3D 移动与视角控制研究参考，不再作为战斗默认推荐方案**。

Date: 2026-12-24  
Target Build: `SilverPalace` (`official_cn`, Unreal Engine 5, Windows 11 x64)  
Driver & SDK: `Nefarius Virtual Gamepad Emulation Bus` (`ViGEmBus` kernel driver `RUNNING`), `maa-framework-go/v4` (`MaaGamepadControlUnit.dll` + `ViGEmClient.dll` already bundled in `maafw/`).

---

## 1. Research Verdict: **NON-COMBAT 3D NAVIGATION RESEARCH ONLY (Combat Uses KBM)**

- **Do NOT replace 2D UI control with Gamepad.** Gamepad focus-cursor navigation shifts top-bar icons (`设置` gear shifts left when `≡` badge appears), hides KBM shortcut badges (`H`/`J`/`Tab`/`Alt`), and breaks direct coordinate clicks/drags (`发报`, `咖啡工坊`, `世界地图`, `同谋赠礼`, `银河商港`).
- **Combat uses KBM.** Active real-time combat relies on foreground keyboard & mouse (`Win32 SendInput` scancodes).
- **Non-combat 3D movement / camera research findings**: `SilverPalace` accepts XInput virtual Xbox 360 controller input **completely in the background (unfocused window)** with **ZERO physical cursor movement** (`cursor={924,609} -> {924,609}`, `cursor={931,609} -> {931,609}`) and **ZERO foreground window hijack**, and `maa.NewGamepadController(nil, maa.GamepadTypeXbox360, win32.ScreencapNone)` coexists alongside `Win32Controller` (`ScreencapFramePool` + `InputSendMessageWithCursorPos` + `InputSendMessage`).

---

## 2. Empirical Test Results (Live `SilverPalace` Window `HWND 0xc043e`)

### Test A — Unfocused Background 3D Control (`fg=1180842 != game=787518`)
| Input | Duration | Frame Diff (3D Viewport) | Minimap Diff | Physical Cursor | Visual Verification |
|---|---|---|---|---|---|
| `TouchRightStick(+28000, 0)` | 500 ms | `33.02` | `3.93` | Unchanged `(924,609)` | Camera rotated right ~60° smoothly; HUD switched to Xbox glyphs |
| `TouchLeftStick(0, +30000)` | 500 ms | `19.56` | `17.93` | Unchanged `(924,609)` | Character ran forward in background |

### Test B — Analog Precision, Pitch & Simultaneous Dual-Stick
| Test | Input | Result |
|---|---|---|
| 45° Diagonal Movement | `TouchLeftStick(+23000, +23000)` 450 ms | Smooth 45° diagonal run (`fullDiff=19.22`, `minimapDiff=14.54`), zero cursor move |
| Vertical Pitch Sign | `TouchRightStick(0, +24000)` 450 ms | `+Y` pitches camera **UP** (`diff=43.63`), `-Y` pitches **DOWN** (`diff=44.50`) |
| Right-Stick Symmetry | `±32767` for 500 ms / 1000 ms | Symmetric left/right response (`28.67` vs `28.38` @ 500 ms; `33.54` vs `33.79` @ 1000 ms) |
| **Simultaneous Dual-Stick** | `LeftStick(0, +28000)` + `RightStick(+18000, 0)` 450 ms | **Confirmed working in background** (`fullDiff=24.56`, `minimapDiff=19.83`, curved run + camera pan simultaneously) |

### Test C — D-Pad Party Switching & Confirmed Xbox 360 Mapping
Empirical D-Pad probing matched the exact fixed compass layout of the bottom-left radial squad wheel (`outer-halo` verified):
- **`ButtonDpadUp`** → **Slot 1** (Top; when KO'd opens `选择复苏道具`, dismissed cleanly by `ButtonB`)
- **`ButtonDpadLeft`** → **Slot 2** (Left; halo score jumped `9 → 527`)
- **`ButtonDpadDown`** → **Slot 3** (Bottom; halo score jumped `16 → 573`)
- **`ButtonDpadRight`** → **Slot 4** (Right; halo score jumped `19 → 309`)

Observed Overworld / UI Xbox 360 Glyphs (captured live from HUD):
- `TouchLeftStick`: 360° analog movement (continuous speed + exact heading)
- `TouchRightStick`: Smooth camera yaw (`±X`) & pitch (`+Y` up / `-Y` down)
- `A` (`ButtonA`): Jump / Confirm (`确认`)
- `B` (`ButtonB`): Back / Cancel (`返回` / `取消`, closes `搭档` & `MENU` in background)
- `Y` (`ButtonY`): Mount (`召唤马匹`)
- `LB` (`ButtonLB`): Function Wheel (`功能轮盘`) / Prev Tab
- `RB` (`ButtonRB`): Sprint (`冲刺`) / Next Tab
- `LT` (`TouchLeftTrigger`): Observe (`观察`)
- `RT` (`TouchRightTrigger`): Grapple (`抓取`)
- `Start` (`ButtonStart`): Open `MENU` (`ESC` equivalent)
- `RS` (`ButtonRightThumb`): `脱离卡死` (in `MENU`)

*(Live-verified in `设置 -> 控制器` (`方案一`) AND inside active `简化模式` combat arena `实战锻炼`:)*

| Action | Overworld (`方案一`) | Combat — `简化模式` (Default) | Combat — `经典模式` | Live Proof |
|---|---|---|---|---|
| Normal Attack / Interact | `X` (`0x4000`) | **`X`** (`0x4000`) | `X` (`0x4000`) | 3× `X` (`75ms` hold) -> 986 crit double kill; 10-enemy wave wiped |
| Parry (`化解`) | — | **`LB`** (`0x0100`) | `RT` (`TouchRightTrigger`) | Live QTE `[LB] 化解` cropped (`qte_parry_lb.png`), 18/18 live parries |
| Dodge (`闪避`) / Sprint | `RB` (`0x0200`) | **`A`** (`0x1000`) | `RB` (`0x0200`) | Right HUD `闪避 [A]`; QTE OCR gate catches `(A) 闪避` |
| Skill (`战技`) | `LT` (Observe) | **`Y`** (`0x8000`) | `LT` (`TouchLeftTrigger`) | `Y` triggered `极温 3646` + skill cooldown icon |
| Ultimate (`绝技`) | — | **`RB`** (`0x0200`) | `RB` (`0x0200`) | Orange Ult ring `RB`; Ashley Stage 1 -> 11.6s hold -> Stage 2 finisher |
| Execute (`处决`) | — | **`B`** (`0x2000`) | `B` (`0x2000`) | Official diagram `B 处决`; QTE OCR gate catches `(B) 处决` |
| Lock-On (`锁定`) | — | **`RS`** (`0x0080`) | `RS` (`0x0080`) | Right HUD `锁定 [RS]` |
| Party Switch `1/2/3/4` | `D-Pad ↑/←/↓/→` | `D-Pad ↑/←/↓/→` | `D-Pad ↑/←/↓/→` | Exact 1:1 compass match to bottom-left radial wheel |
| Camera Yaw (`RightStick ±X`) | `±32767` | `250ms = ±7.0°`, steady-state `206°/s` | Symmetric `<2°` | CompassSensor measured `+59.67°` vs `-57.42°` @ 500ms |

---

## 3. Hybrid Mode Transition Gotchas & Architecture Design

1. **Instant UI Mode Flip (`Gamepad ↔ KBM`)**:
   - Sending any Win32 keyboard/mouse event while in Gamepad HUD mode immediately flips the UI back to KBM glyphs (`H`/`J`/`Tab`/`Alt` reappear; `MENU` gear shifts back to `(1038, 216)`).
   - **Mitigation**: Whenever leaving a 3D Gamepad phase (combat / homing) to enter a 2D Win32 phase (Ariadne menus, map, rewards), emit a single neutral KBM wake (e.g. harmless key/cursor ping) + `100ms` settle so all existing 2D coordinates and templates remain 100% invariant.
2. **Driver Availability & Graceful Fallback**:
   - `ViGEmBus` is an optional third-party Windows kernel driver (not preinstalled on clean Windows).
   - `internal/platform` should probe `maa.NewGamepadController(nil, maa.GamepadTypeXbox360, win32.ScreencapNone)` lazily on demand (gated by config `input.gamepad_3d_mode = "auto" | "off"`).
   - If `ViGEmBus` is unavailable or `PostConnect` fails, log once and fall back transparently to existing KBM/Mouse `Actuators` with zero user-facing crash.
3. **Potential Benefits for Non-Combat 3D Navigation Research**:
   - **Zero mouse hijack during 3D running**: User can keep using their mouse/desktop freely while background 3D navigation runs (only brief Win32 clicks for 2D menus remain).
   - **True 360° vector steering**: Instead of quantizing movement into 8 WASD directions and twitching the camera, `LeftStick` can steer directly along `(sin θ, cos θ)` while `RightStick` tracks smoothly in parallel.
   - **Zero speed-hysteresis mouse drift**: Right-stick angular rate is determined by stick deflection × hold time, eliminating Win32 mouse acceleration / raw-input clipping issues.
