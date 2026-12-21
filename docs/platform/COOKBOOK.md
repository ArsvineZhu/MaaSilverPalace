# MaaSilverPalace 平台工程配方

面向全平台协作者的高频操作手册，覆盖双语资源叠加、`Resource` + `AgentServer` 双端注册、MaaFramework 6.0 Pipeline v2 编写以及离线/在线调试工具流。

具体玩法域的专属配方（如目录增补、单玩法分析命令）见 `docs/domains/` 下对应域文档。

---

## 配方 1：配置 `zh_cn` + `en_us` 分层资源叠加与双语 OCR

MaaFramework 按 `resource[].path` 列表顺序加载目录，后加载的目录覆盖前者：
- **图片与模型**：按相对路径替换（如 `en_us/image/...` 覆盖 `base/image/...`）。
- **Pipeline JSON 节点**：按节点名覆盖顶层字段（注意：`next` 等数组字段是整块替换，不会自动追加合并）。

### 目录与 `assets/interface.json` 叠加结构

```text
assets/resource/
├── base/                    # 语言无关的逻辑 Pipeline、共用图标、核心数据目录、双语基础 OCR 模型
│   ├── data/                # ui_layout.json ("overlay": false) 与核心目录数据
│   ├── model/ocr/           # 统一放置 MaaCommonAssets/OCR/ppocr_v6/small
│   └── pipeline/
├── en_us/                   # 英文语言覆写层
│   ├── data/ui_layout.json  # 可选局部覆盖 ("overlay": true)
│   └── pipeline/
└── zh_cn/                   # 简体中文语言覆写层
    ├── data/ui_layout.json  # 可选局部覆盖 ("overlay": true)
    └── pipeline/
```

在 `assets/interface.json` 中声明资源栈：

```json
"resource": [
  {
    "name": "Global-EN",
    "label": "$resource.global_en",
    "path": ["{PROJECT_DIR}/resource/base", "{PROJECT_DIR}/resource/en_us"]
  },
  {
    "name": "CN",
    "label": "$resource.cn",
    "path": ["{PROJECT_DIR}/resource/base", "{PROJECT_DIR}/resource/zh_cn"]
  }
]
```

### 双语锚点与归一化匹配要点

1. 在 `ui_layout.json` 中为每个状态维护 `ocr_anchors.en_us` 与 `ocr_anchors.zh_cn`，通过 `roi_ref` 引用顶层 `rois` 坐标表，避免重复硬编码像素坐标。
2. 仅需覆写个别语种坐标或锚点时，在语种覆写层放置精简 `ui_layout.json` 并标记 `"overlay": true`，`scripts/verify_repo.py schemas pipelines` 原生支持校验；分片领域数据统一置于仓库根 `data/{combat,bounties,hilbert,scarlet_gambit}/`。
3. 使用 `ppocr_v6/small` 等多语种模型时，英文紧字距文本可能粘连或偶发变音符。所有 OCR 锚点与文本检索必须先执行 **NFKD 变音剥离 + 去空白 + 小写归一化**：

```python
import re
import unicodedata

def normalize_ocr_text(text: str) -> str:
    decomposed = unicodedata.normalize("NFKD", text)
    stripped = "".join(ch for ch in decomposed if not unicodedata.combining(ch))
    return re.sub(r"\s+", "", stripped).lower()
```

4. 若纯英文场景必须强制保留严格空格分词，可在 `assets/resource/en_us/model/ocr/` 叠加层中单独覆写 `ppocr_v4/en_us` 的 `rec.onnx` 与 `keys.txt`。

---

## 配方 2：将自定义识别与动作同时接入 CLI 与 `AgentServer`

通用 GUI 客户端（MXU / MFAAvalonia / MaaPiCli）通过 IPC 启动 `agent/main.py` 托管 Python 自定义组件，而本地 CLI 与离线 `pytest` 则直接注册到 `Resource`。两种路径必须共用同一套注册接口与配置传递机制。

### 1. 定义目标无关的共享注册函数

`Resource` 与 `AgentServer` 均实现 `.register_custom_recognition(name, obj)` 与 `.register_custom_action(name, obj)`：

```python
from typing import Protocol
from maa.custom_action import CustomAction
from maa.custom_recognition import CustomRecognition

class ComponentRegistryTarget(Protocol):
    def register_custom_recognition(self, name: str, recognition: CustomRecognition) -> bool: ...
    def register_custom_action(self, name: str, action: CustomAction) -> bool: ...

def register_components(target: ComponentRegistryTarget, session: TaskSession) -> None:
    for name, reco in create_recognizers().items():
        target.register_custom_recognition(name, reco)
    for name, act in create_actions(session).items():
        target.register_custom_action(name, act)
```

### 2. 编写薄 IPC 入口 `agent/main.py`

读取标准 `PI_*` 环境变量（`PI_USER_DATA_DIR`、`PI_RESOURCE`、`PI_CLIENT_LANGUAGE`），不在安装目录直接写文件：

```python
import os
import sys
from pathlib import Path
from maa.agent.agent_server import AgentServer
from maa.toolkit import Toolkit

def main() -> int:
    socket_id = sys.argv[-1]
    user_dir = Path(os.environ.get("PI_USER_DATA_DIR") or ".")
    user_dir.mkdir(parents=True, exist_ok=True)
    Toolkit.init_option(user_dir)

    session = TaskSession()
    register_components(AgentServer, session)

    if not AgentServer.start_up(socket_id):
        return 1
    try:
        AgentServer.join()
    finally:
        AgentServer.shut_down()
    return 0
```

### 3. 通过 `pipeline_override` 传参并在入口重置会话

`AgentServer` 子进程在 GUI 会话期间常驻存活，不会在每次任务结束后重启 Python：
- 在每条任务的入口节点（如 `SP_Daily_Init`）读取 `pipeline_override` 注入的 `custom_action_param` 或 `attach` 字段，并立即调用 `session.reset()` 清空上一轮运行的计数器与缓存。
- 本地 CLI 与 `assets/interface.json` 走同一套 `pipeline_override` 覆写协议，确保无头运行与 GUI 运行行为一致。

---

## 配方 3：编写合规的 MaaFramework 6.0 Pipeline v2 节点

1. **显式 v2 结构**：始终使用 `recognition: {"type": ..., "param": {...}}` 与 `action: {"type": ..., "param": {...}}`，不使用已废弃的扁平 v1 写法。
2. **用 `[JumpBack]` 处理瞬态弹窗**：在 `next` 中通过 `[JumpBack]` 挂载弹窗关闭节点，命中返回后自动恢复原节点的后续判定；禁止使用旧式 `interrupt`，也不要在 `on_error` 中依赖 `[JumpBack]`。
3. **默认零体力安全门控**：将消耗体力或货币的分支默认设为关闭，仅当用户显式在 `interface.json` 中选择开启时通过 `pipeline_override` 激活对应分支节点。

```json
{
  "SP_Daily_ExampleEntry": {
    "recognition": {
      "type": "OCR",
      "param": {
        "roi": [100, 60, 260, 60],
        "expected": ["活动", "Events"]
      }
    },
    "action": {
      "type": "Click",
      "param": {}
    },
    "next": [
      "[JumpBack]SP_Common_DismissPopup",
      "SP_Daily_ExampleClaim"
    ],
    "on_error": [
      "SP_Common_ReturnMainWorld"
    ]
  }
}
```

编辑后立即执行低噪校验，确认零语法错误、零悬空节点、零缺失模板路径：

```powershell
uv run python scripts/verify_repo.py schemas pipelines
```

---

## 配方 4：离线帧回放与可视化管道调试

### 1. 用 `CustomController` 实现离线帧回放单测

由于 `maafw==6.0.0` Python wheel 不包含 `MaaDbgControlUnit.dll`，离线测试统一使用基于 `CustomController` 的内存帧控制器，直接将 `1280×720` PNG 注入 `Tasker`：

```python
import cv2
from maa.controller import Controller, CustomController
from maa.resource import Resource
from maa.tasker import Tasker

class InMemoryFrameController(CustomController):
    def __init__(self, frame_bgr) -> None:
        super().__init__()
        self._frame = frame_bgr

    def connect(self) -> bool:
        return True

    def request_uuid(self) -> str:
        return "offline-frame"

    def screencap(self):
        return self._frame.copy()

# 注意：检查连接态需通过父类描述符（详见 GOTCHAS.md 2.1）
frame = cv2.imread("docs/captures/world/example_state.png")
ctrl = InMemoryFrameController(frame)
ctrl.post_connection().wait()
assert bool(Controller.connected.__get__(ctrl, Controller))
```

将故障现场截图固化为离线测试用例，用 `uv run python scripts/verify_repo.py --final` 执行全量门禁与离线回放锁定回归。

### 2. 开启 MaaFramework 调试日志与识别标注图

通过 `Toolkit.init_option(user_dir)` 搭配 `debug` 配置项（`save_draw`、`save_on_error`、`recording`）在 `debug/` 下输出：
- `maafw.log`：节点命中轨迹与耗时明细。
- `vision/`：带识别 ROI 框与置信度分数的标注图。
- `on_error/`：识别失败或超时时的原始现场截图。

### 3. 使用 `MaaDebugger` 与 VS Code `MaaSupport` 实机调优

- **可视化单步调试 Pipeline**：按需通过 `uvx` 启动 `MaaDebugger`（默认 `http://127.0.0.1:8011`），无需污染项目依赖，实时查看 OCR / TemplateMatch 分数、命中框与 `next` 跳转链：

```powershell
uvx MaaDebugger
```

- **精准裁图取 720p ROI**：安装 VS Code 扩展 `nekosu.maa-support`（`MaaSupport`），可直接在 `1280×720` 截图上框选导出标准 `[x, y, w, h]` ROI，并获得 `pipeline/*.json` 与 `assets/interface.json` 的 Schema 补全、悬停提示与节点跳转。
- **无头集成验证**：通过 `MaaPiCli` 直接加载 `assets/interface.json` 验证控制器枚举、资源叠层与 `AgentServer` 握手链路。
