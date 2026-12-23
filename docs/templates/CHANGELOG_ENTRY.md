# Changelog 编写模板

日常提交涉及玩家或开发者可见改动时，直接向 `CHANGELOG.md` 顶部的 `## [Unreleased]` 对应分类追加条目；发版前将其切换为 `## 0.1.0-dev.<YYMMDD>.<NN> (YYYY-MM-DD)`，并在顶部留回新的空 `## [Unreleased]`。

```markdown
## 0.1.0-dev.YYMMDD.NN (YYYY-MM-DD)

### 代码重构 | Refactor
- 一句话写清核心结构或底层变动

### 新增 | New
- 一句话写清玩家或开发者新增的能力

### 改进 | Improved
- 一句话写清体验、速度或稳定性改进

### 修复 | Fixed
- 一句话写清修复的现象与受影响模块

### 其他 | Other
- 依赖、文档或维护性变更
```

## 约束

- 仅使用上述 5 个标准分类标题，删去没有条目的分类。
- 面向玩家写清实际效果，避免堆砌内部函数名。
- `scripts/render_release_notes.py --check-changelog` 会在 `verify_repo.py contracts` 中机检此结构。
