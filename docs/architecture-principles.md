# MaaSilverPalace 架构规范

本规范规定 MaaSilverPalace 在 Python 3.14+ 与 MaaFramework 6.0 下的硬性工程约束。每条规则均由机器门禁判定；无法判定的表述不作为规范。

## 一、门禁优先与文档纪律

1. **门禁强度分级**：类型系统与协议约束优先于依赖图，依赖图优先于 AST 扫描，AST 扫描优先于正则匹配。
2. **文档只约束，不声称**：规范文档只写当前有效规则、结构不变量与可执行命令，不记录“阶段完成”“已通过”等进度陈述。
3. **事故即门禁**：真实环境暴露的缺陷在修复时同步补齐对应门禁或回归测试。

## 二、单态当前结构（零兼容残留）

1. **唯一形态**：每个领域概念在源码中只保留一套数据模型、一个所有者与一条调用链。旧 `src/maasp/game/`、`src/maasp/composition.py` 与顶层遗留 `resource/` 直接删除，禁止保留 `legacy`、`compat`、`shim`、`*_old`、`*_bak` 过渡文件或别名。
2. **原子迁移**：修改契约、插件注册接口或配置键时，同步更新生产者、消费者、目录声明、测试与文档。
3. **数据与代码分离**：求解器目录表、ROI 坐标、颜色原型与 OCR 词表集中在 `data/{combat,scarlet_gambit}/` 分片 JSON 与 `assets/resource/` 管线 JSON 中，由 11 份 Draft 2020-12 Schema（含分片重组校验）强制约束。

## 三、5 层严格单向 DAG 与跨场景/领域内边界

```text
L0  platform
 <- L1  vision, c3
 <- L2  ariadne
 <- L3  domains/{dailies, combat, minigames/coffeehouse, minigames/scarlet_gambit}
 <- L4  catalog, host, cli
```

- 下层禁止引用上层。
- L3 兄弟领域之间零交叉导入；外部包只能导入领域根 `maasp.domains.<d>`。
- L2/L3 禁止直接导入 `maa.tasker` 执行裸 OCR；须经 L1 `maasp.vision` 或 L0 `maasp.platform`。
- **导航与管线边界**：跨场景路由、状态恢复与 2D 优先回退归 L2 `AriadneRouter`；领域内原子识别与步骤流归 `assets/resource/**/pipeline/domains/**`。
- 特权系统模块 `ctypes` / `winreg` / `subprocess` 仅限 `src/maasp/platform/` 与 `scripts/`。
- `maa.agent.agent_server` 仅限 `src/maasp/host/` 与 `agent/main.py`（防止提前切入 C 库 AgentServer 模式）。

## 四、单一真相源与资源树规范（`RG-01`..`RG-04`）

1. **配置注册表**：可调阈值、超时与容量集中登记于 `config/registry.toml`。L1 `c3`、L2 `ariadne` 与 L3 `domains` 禁止为已注册键提供数值字面量影子默认值。
2. **能力目录**：`src/maasp/catalog/` 是 PI v2 `assets/interface.json`、CLI 动词与红线默认值的唯一声明源。
3. **唯一 MAA 资源树（`assets/resource/`）**：
   - `assets/resource/base/` 承载完整管线拓扑、OCR 模型与通用图像模板。
   - `assets/resource/<locale>/`（`zh_cn`、`en_us` 等）仅为薄覆盖层，仅允许 `recognition`、`focus`、`$comment` 键，禁止携带 `next` / `on_error` / `action` / `attach`，且覆写 `recognition` 时须保留 `base` 的 `roi`（防止 MaaFW C++ 结构体替换将 ROI 重置为全屏）。
   - `assets/interface.json` 的每个 `resource[*].path` 必须以 `{PROJECT_DIR}/resource/base` 开头，禁止 `../resource` 父路径越界，并覆盖全部 `task[*].entry`。
4. **分组子目录与前缀归属（`RG-02`）**：管线文件禁止平铺在 `pipeline/*.json`，须归入 `lifecycle/`、`navigation/`、`domains/dailies/`、`domains/combat/`、`domains/minigames/coffeehouse/`、`domains/minigames/scarlet_gambit/`，节点 ID 前缀由 `scripts/resgate.py` 强制校验。
5. **拓扑图谱**：`ARCHITECTURE_MAP.md` 由 `scripts/gen_architecture_map.py` 确定性生成（递归扫描 `assets/resource/**/pipeline/**/*.json` 与 `data/**/*.json` 分片），无时间戳字段，`--check` 保证零漂移。

## 五、文件长度与类型纪律

1. **硬上限**：所有 `.py` 文件 `<= 700` 行（`AG-05`），管线 JSON `<= 350` LOC 且 `<= 20` 节点（`RG-01`），数据集 JSON `<= 600` LOC（`RG-01`），均无豁免注释。
2. **零忽略注释**：`src/`、`agent/`、`scripts/`、`tests/` 严禁 `# type: ignore` 或 `# pyright: ignore`（`AG-04`）。
3. **生产预算**：`src/` + `agent/` + `scripts/` 生产代码总量由 `tools/loc-budget.toml`（`prod_max = 24000`）约束。

## 六、因果诊断与安全红线

1. **结构化 JSONL 诊断**：运行日志与错误上下文写入统一 JSONL 诊断流，由 `maasp dev diag --json` 读取，不与业务输出混杂。
2. **确定性退出码**：CLI 统一使用 `0`（成功）、`1`（运行/环境失败）、`2`（用法错误）、`4`（精力/空闲行程红线拦截）。
3. **零消耗默认**：默认任务与选项不得触发精力、空闲行程、付费货币消耗或右上角 `+` 按钮点击。
