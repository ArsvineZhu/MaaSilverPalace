## 变更摘要

- **关联层级**：`L0 platform` / `L1 vision|c3` / `L2 ariadne` / `L3 domains` / `L4 catalog|host|cli`
- **核心改动**：

## 门禁自检清单

- [ ] `uv run python scripts/verify_repo.py --final` 全绿通过（含 `archgate` `AG-01..AG-05`、`basedpyright` 0 error、`ruff`、单文件 `<= 700` LOC 与总生产代码预算）
- [ ] 未修改既有游戏资源目录（`resource/` 与 `assets/resource/`）或已通过 Pipeline/Schema 双向校验
- [ ] 新增可调阈值统一声明于 `config/registry.toml`，业务层无魔法数字影子默认值与 `# type: ignore`
- [ ] 保持默认 `0` 精力消耗、`0` 空闲行程消耗与右上角体力 `+` 禁点安全红线
