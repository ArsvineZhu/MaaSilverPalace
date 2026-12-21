# MaaSilverPalace 术语表

| 术语 | 英文 / 代码符号 | 定义 |
| --- | --- | --- |
| Ariadne 路由 | `AriadneRouter` (`src/maasp/ariadne/`) | L2 状态与空间统一导航器，负责跨场景 `sp://...` URI 解析、2D 优先路径规划与确定性回退锚点；领域内原子流程归 MAA 管线。 |
| `StateURI` 与 `@spot` 空间租约 | `sp://<area>/<node>[@spot]` | 表示逻辑界面或大世界锚点的统一地址格式；`@spot` 声明目标点位的空间租约，保证进入与退出时状态可恢复。 |
| 2D 优先 Dijkstra 路由 | 2D-First Dijkstra Routing | 优先通过确定性菜单与传送边完成跳转，仅在无直达 UI 边时退回 3D 行走与镜头伺服，降低失控风险。 |
| 视觉引擎与帧上下文 | `VisionEngine` / `FrameContext` | L1 唯一视觉与 OCR 门面，集中管理单帧缓存、ROI 裁切与模型推理生命周期；L2/L3 禁止绕过其直接调用 `maa.tasker`。 |
| 开放 `N` 语系链 | `LocaleChain` | 支持按优先级叠加 `N` 个语系资源层（`assets/resource/{zh_cn,en_us,...}`）的 OCR 与锚点匹配链，业务逻辑仅依赖语言无关 `id`。 |
| 薄语系覆盖层 | Thin Locale Overlay (`RG-03`) | 置于 `assets/resource/<locale>/pipeline/` 下的最小覆盖文件，仅允许 `recognition`、`focus`、`$comment` 键且须保留 `base` 的 `roi`。 |
| 分片领域数据集 | Sharded Domain Dataset (`data/`) | 位于 `data/{combat,scarlet_gambit}/` 的求解器与 UI 布局 JSON 分片（单文件 `<= 600` LOC），校验时由 `verify_repo.py schemas` 重组验证。 |
| 资源治理门禁 | `scripts/resgate.py` (`RG-01`..`RG-04`) | 强制执行唯一资源根、管线/数据体积上限、分组子目录与节点前缀归属、薄覆盖层纯度、Profile 完整性与模板存在性的机检脚本。 |
| 输入总线与前台租约 | `InputBus` / `ForegroundLease` | L0 唯一输入协调机制；后台默认使用 `SendMessageWithCursorPos`，仅在拖拽/滚动/3D 伺服期间借用前台 `Seize` 并在退出时归还。 |
| 3C 执行器与镜头伺服 | `Actuators3C` / `CameraServo` | L1 三维移动、交互与闭环视角控制原语，配合 `WorldHudSensor`、`MinimapCompassSensor`、`MarkerSensor`、`ApproachSkill`、`UnstuckSkill` 与 `CombatMotorSkill` 工作。 |
| 领域插件 | `DomainPlugin` | L3 隔离业务模块（`DAILIES_PLUGIN`、`COMBAT_PLUGIN`、`COFFEEHOUSE_PLUGIN`、`SCARLET_GAMBIT_PLUGIN`）向 L4 组合根暴露的唯一注册契约。 |
| 能力目录与 PI v2 接口 | `maasp.catalog` / `assets/interface.json` | 全部任务、选项、预设、风险等级与 CLI 动词的单一真相源；由 `compile_interface_json()` 执行确定性编译与字节级漂移检查。 |
| 精力与空闲行程红线 | Stamina (`精力`) / Free Time (`空闲行程`) Redlines | 默认零消耗安全约束：`SG_ClaimRewards`、`Coffee_ClaimRewards` 默认 `skip`，`Stamina_SpendGuard` 默认 `dry_run_only`，付费解锁与右上角 `+` 按钮物理隔离；CLI 未显式授权时返回退出码 `4`。 |
