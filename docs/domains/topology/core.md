# Ariadne 子拓扑：core

> 对应 `internal/ariadne/topology/00_core.json` 真相源的拓扑参考文档。

**模块范围**：核心外壳：启动、全局浮层、大世界、ESC 枢纽与世界地图

- 本模块节点数：`16`
- 显式跳转边：`8` 条；路由器隐式合成返回边：`7` 条
- 返回总览：[docs/game/topology/README.md](README.md)

## 1. 交互状态流转图

实线 `-->` 表示模块 JSON 中声明的显式跳转边；虚线 `-.->` 表示 `Ariadne` 根据 `chrome_class` 自动合成的返回/主页边；圆角矩形表示跨模块锚点。

```mermaid
flowchart TD
    n_about_blank["about:blank\n[blank]"]
    n_sp___overlay_refill_trap["sp://overlay/refill_trap\n[trap]"]
    n_sp___overlay_refill_modal["sp://overlay/refill_modal\n[overlay]"]
    n_sp___overlay_no_stamina_prompt["sp://overlay/no_stamina_prompt\n[overlay]"]
    n_sp___overlay_reward["sp://overlay/reward\n[overlay]"]
    n_sp___boot_monthly_card["sp://boot/monthly_card\n[overlay]"]
    n_sp___boot_bilibili_login["sp://boot/bilibili_login\n[overlay]"]
    n_sp___boot_loading["sp://boot/loading\n[blank]"]
    n_sp___boot_login["sp://boot/login\n[anchor]"]
    n_sp___world_idle["sp://world/idle\n[anchor]"]
    n_sp___menu_root_p1["sp://menu/root/p1\n[stack_view]"]
    n_sp___menu_root_p2["sp://menu/root/p2\n[stack_view]"]
    n_sp___menu_settings["sp://menu/settings\n[stack_view]"]
    n_sp___map_world["sp://map/world\n[stack_view]"]
    n_sp___map_pin_drawer["sp://map/pin_drawer\n[stack_view]"]
    n_sp___menu_map_pin["sp://menu/map_pin\n[stack_view]"]
    n_sp___boot_login -->|"Click (639,507)"| n_sp___world_idle
    n_sp___world_idle -->|"Key ESC"| n_sp___menu_root_p1
    n_sp___menu_root_p1 -->|"Key ESC"| n_sp___world_idle
    n_sp___menu_root_p2 -->|"Key ESC"| n_sp___world_idle
    n_sp___menu_root_p1 -->|"Click (1122,344)"| n_sp___menu_root_p2
    n_sp___menu_root_p2 -->|"Click (162,344)"| n_sp___menu_root_p1
    n_sp___menu_root_p1 -->|"Click (1040,216)"| n_sp___menu_settings
    n_sp___menu_root_p1 -->|"Click (1052,304)"| n_sp___map_world
    n_sp___boot_bilibili_login -.->|"等待登录完成"| n_sp___boot_login
    n_sp___menu_settings -.->|"合成: ESC 弹栈"| n_sp___menu_root_p1
    n_sp___menu_settings -.->|"合成: 主页 (1179,42)"| n_sp___world_idle
    n_sp___map_world -.->|"合成: ESC 弹栈"| n_sp___world_idle
    n_sp___map_world -.->|"合成: 主页 (1179,42)"| n_sp___world_idle
    n_sp___map_pin_drawer -.->|"合成: 右上关闭/返回 (1230,42)"| n_sp___map_world
    n_sp___menu_map_pin -.->|"合成: 右上关闭/返回 (1230,42)"| n_sp___map_world
```

## 2. 节点契约表（1280×720）

| StateURI                         | Kind         | ChromeClass       | ParentURI           | 主 ROI                 | 识别关键词                                                                                                                                                                                |
| :------------------------------- | :----------- | :---------------- | :------------------ | :--------------------- | :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `about:blank`                    | `blank`      | —                 | —                   | —                      | —                                                                                                                                                                                         |
| `sp://overlay/refill_trap`       | `trap`       | —                 | —                   | `[310, 170, 660, 380]` | ZH: 哲人石 / 哲石炼取 / 礼包中心 / 晶体兑取 / 请适度娱乐 / 充值 / 破幕1次 / 破幕10次 / ¥ / ￥ ; EN: Philosopher's Stone / Gift Center / Top Up / Recharge / Curtain Call / Summon / Gacha |
| `sp://overlay/refill_modal`      | `overlay`    | —                 | —                   | `[310, 170, 660, 380]` | ZH: 空闲行程补充 / 选择空闲行程补充方式 / 补充空闲行程 / 精力补充 / 选择精力补充方式 / 补充精力 ; EN: Refill Stamina / Refill Free Time                                                   |
| `sp://overlay/no_stamina_prompt` | `overlay`    | —                 | —                   | `[240, 220, 800, 210]` | ZH: 当前精力不足 / 结束后无法获得奖励 / 是否开启历练 ; EN: Insufficient Stamina / no rewards                                                                                              |
| `sp://overlay/reward`            | `overlay`    | —                 | —                   | `[360, 220, 560, 460]` | ZH: 获得奖励 / 获得以下 / 点击空白 / 点击任意处 ; EN: Rewards Obtained / Tap to Continue / Click anywhere                                                                                 |
| `sp://boot/monthly_card`         | `overlay`    | —                 | —                   | `[460, 170, 360, 440]` | ZH: 剩余天数 / 点击领取 / 点击空白区域关闭 / 新月的特许 ; EN: Days Remaining / Monthly Pass / Claim                                                                                       |
| `sp://boot/bilibili_login`       | `overlay`    | —                 | —                   | `[340, 140, 600, 440]` | ZH: 哔哩哔哩 / B站账号登录 / 账号密码登录 ; EN: bilibili                                                                                                                                  |
| `sp://boot/loading`              | `blank`      | —                 | —                   | `[0, 560, 1280, 160]`  | ZH: 正在检查资源完整性 / 检查资源 / 连接中 / 重归白银城 / 编译着色器 / 加载中 ; EN: Checking resource / Connecting / Loading / Compiling Shaders                                          |
| `sp://boot/login`                | `anchor`     | —                 | —                   | `[460, 470, 360, 75]`  | ZH: CLICK TO START / 点击开始 ; EN: CLICK TO START / Click to Start                                                                                                                       |
| `sp://world/idle`                | `anchor`     | —                 | —                   | `[1120, 665, 155, 45]` | ZH: 功能轮盘 ; EN: Function Wheel / Wheel / Tab                                                                                                                                           |
| `sp://menu/root/p1`              | `stack_view` | `class_a_full`    | `sp://world/idle`   | `[240, 295, 870, 175]` | ZH: 城中大事 / 待办事项 / 侦探行令 ; EN: City Events / To-Do                                                                                                                              |
| `sp://menu/root/p2`              | `stack_view` | `class_a_full`    | `sp://world/idle`   | `[320, 295, 790, 175]` | ZH: 侦探联盟 / 悬赏缉录 / 雀鸟邮件 ; EN: Detective League / Bounty                                                                                                                        |
| `sp://menu/settings`             | `stack_view` | `class_a_full`    | `sp://menu/root/p1` | `[50, 15, 160, 60]`    | ZH: 设置 ; EN: Settings                                                                                                                                                                   |
| `sp://map/world`                 | `stack_view` | `class_a_full`    | `sp://world/idle`   | `[45, 18, 210, 56]`    | ZH: 探索度 ; EN: Exploration                                                                                                                                                              |
| `sp://map/pin_drawer`            | `stack_view` | `class_c_no_home` | `sp://map/world`    | `[915, 638, 335, 50]`  | ZH: 前往 / 追踪 ; EN: Go To / Track                                                                                                                                                       |
| `sp://menu/map_pin`              | `stack_view` | `class_c_no_home` | `sp://map/world`    | `[960, 620, 260, 75]`  | ZH: 快速移动 ; EN: Fast Travel / Quick Move                                                                                                                                               |

## 3. 显式跳转边表

| From                | To                   | Trigger | 参数                          | Expected URIs                                                    | 栈/点位语义  |
| :------------------ | :------------------- | :------ | :---------------------------- | :--------------------------------------------------------------- | :----------- |
| `sp://boot/login`   | `sp://world/idle`    | `click` | xy=[639, 507]                 | `sp://boot/loading`, `sp://boot/monthly_card`, `sp://world/idle` | reset->world |
| `sp://world/idle`   | `sp://menu/root/p1`  | `key`   | key=ESC, settle=1800ms        | `sp://menu/root/p1`, `sp://menu/root/p2`                         | push         |
| `sp://menu/root/p1` | `sp://world/idle`    | `key`   | key=ESC                       | `sp://world/idle`                                                | reset->world |
| `sp://menu/root/p2` | `sp://world/idle`    | `key`   | key=ESC                       | `sp://world/idle`                                                | reset->world |
| `sp://menu/root/p1` | `sp://menu/root/p2`  | `click` | xy=[1122, 344]                | `sp://menu/root/p2`                                              | —            |
| `sp://menu/root/p2` | `sp://menu/root/p1`  | `click` | xy=[162, 344]                 | `sp://menu/root/p1`                                              | —            |
| `sp://menu/root/p1` | `sp://menu/settings` | `click` | xy=[1040, 216]                | `sp://menu/settings`                                             | push         |
| `sp://menu/root/p1` | `sp://map/world`     | `click` | xy=[1052, 304], settle=1200ms | `sp://map/world`                                                 | push         |
