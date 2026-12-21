# MaaSilverPalace 平台已知坑点与避坑指南

本文记录在《白银之城》(`SilverPalace`) PC 客户端与 `maafw==6.0.0` 平台层开发中已经复现并验证解决的通用工程陷阱。每条均包含现象、根因与已验证解法。

具体玩法域的专属 UI、动画或机制坑点请查阅 `docs/domains/` 下对应域的 `gotchas.md`。

---

## 1. Windows 与 `UnrealWindow` 窗口交互陷阱

### 1.1 非管理员权限下输入被 UIPI 静默丢弃
- **现象**：在普通权限终端运行自动化时，窗口枚举可发现目标窗口、`FramePool` 截屏正常，但所有鼠标点击与键盘输入均无响应。
- **根因**：《白银之城》PC 客户端以管理员权限运行；Windows UIPI（用户界面特权隔离）会静默丢弃低权限进程向高权限 `UnrealWindow` 发送的输入消息。
- **解法**：所有实机控制终端与宿主进程必须以**管理员权限**启动；在 `assets/interface.json` 的 Win32 控制器配置中显式声明 `"permission_required": true`。

### 1.2 窗口标题末尾带有两个空格
- **现象**：使用精确相等 `window_name == "SilverPalace"` 查找窗口始终返回空。
- **根因**：实机运行中的客户端窗口标题为 `'SilverPalace  '`（末尾含 2 个尾随空格）。
- **解法**：Python 侧固定按 `class_name == "UnrealWindow"` 且 `window_name.startswith("SilverPalace")` 匹配；`assets/interface.json` 中使用 `"class_regex": "^UnrealWindow$"` 与 `"window_regex": "^SilverPalace\\s*$"`。

### 1.3 Windows 150% DPI 缩放与 `target_short_side=720`
- **现象**：在 150% DPI 缩放的高分屏上，Win32 逻辑客户区返回 `1280×720`，但 `FramePool` 原始抓取分辨率为 `1920×1080`（`controller.resolution == (1920, 1080)`），直接用物理分辨率坐标点击或裁剪会整体偏移。
- **解法**：始终启用 `controller.set_screenshot_target_short_side(720)`（PI v2 控制器声明 `"display_short_side": 720`）。配置后 `cached_image` 统一归一化为 `(720, 1280, 3)` BGR，`post_click` / `post_swipe` 也直接接收该 `1280×720` 坐标空间内的坐标。使用 Pillow 保存或处理图像前需先执行 BGR -> RGB 转换（`img[..., ::-1]`）。

### 1.4 多数 Win32 输入模式在 `UnrealWindow` 上失效或破坏窗口
- **现象**：
  - `PostMessage`、`SendMessage`、`PostMessageWithCursorPos`：点击在 `UnrealWindow` 中不可靠或完全无响应（部分社区旧配置错误使用了 `PostMessageWithCursorPos`）。
  - `PostMessageWithWindowPos`、`SendMessageWithWindowPos`：会强行移动游戏窗口，触发 `FramePool` 捕获瞬态畸变分辨率（例如 `1290×720`）。
- **解法**：后台点击与按键一律采用 `SendMessageWithCursorPos`（鼠键均稳定触发，且**不抢占前台焦点**，`is_foreground: False -> False`）。

### 1.5 滚轮、拖拽排序与 3D 视角输入必须临时使用 `Seize`
- **现象**：在 `SendMessageWithCursorPos` 后台模式下，鼠标滚轮（`post_scroll`）、UI 拖拽（`post_swipe`）以及依赖原生焦点捕获的 3D 视角/战斗移动无法正常响应。
- **根因**：Unreal 引擎的拖拽状态机、滚轮及视角捕获依赖真实前台焦点与系统级光标捕获。
- **解法**：仅在需要滚轮、拖拽或 3D 前台操作的受限步骤中临时启用 `Seize` 模式（会短暂抢占前台焦点），动作结束后立即调用 `post_inactive()` 释放控制权；全流程无前台需求时保持 `Win32-Background`。

---

## 2. MaaFramework 6.0 与 OCR 运行时陷阱

### 2.1 `CustomController.connected()` 方法遮蔽 `Controller.connected` 属性
- **现象**：对 `CustomController` 子类读取 `controller.connected` 时，返回的是 bound method 对象而非布尔连接态，导致 `if not controller.connected:` 恒为 `False` 并跳过连接检查。
- **根因**：在 `maafw==6.0.0` 中，`CustomController` 定义了名为 `connected()` 的回调方法，遮蔽了父类 `Controller.connected` 属性描述符。
- **解法**：统一通过父类描述符读取底层 C 连接状态：

```python
bool(Controller.connected.__get__(controller, Controller))
```

### 2.2 `maafw` Python wheel 未打包 `MaaDbgControlUnit.dll`
- **现象**：尝试实例化 `DbgController` 运行离线截图测试时，报错缺失 `MaaDbgControlUnit.dll`。
- **根因**：官方发布的 `maafw==6.0.0` Python wheel 未包含 `MaaDbgControlUnit.dll`。
- **解法**：通过继承 `CustomController` 实现内存帧控制器（例如 `StaticImageController`），直接向 `Tasker` 注入本地 `1280×720` PNG 帧完成离线识别与端到端回放测试。

### 2.3 `ppocr_v4/zh_cn` 缺失 ASCII 空格 token 与 `ppocr_v6/small` 选型细节
- **现象**：使用 `MaaCommonAssets` 的 `OCR/ppocr_v4/zh_cn` 识别英文界面时，英文词间空格会丢失（多词英文粘连为单串），且英文印刷体准确率明显低于 v6。
- **实测结论**：
  - `ppocr_v4/zh_cn/keys.txt`（6,623 行）不包含 ASCII 空格字符 `' '`。
  - `OCR/ppocr_v6/small`（50 语种、18,708 行字典）在实测中能正常识别多数英文词间空格，在简体中文与英文 HUD 数字识别准确率上全面胜出（`v4/en_us` 易将英文 HUD 里的数字 `0` 误认成字母 `O` 或丢失首字符），仅在极紧凑字距处可能粘连，并偶发拉丁变音符或小图标误识汉字。
  - 性能方面，`ppocr_v6/small` 在 DirectML 后端下 `1280×720` 全帧推理 `p50 = 399.6ms`，比 CPU 快 `4.4×`。
- **解法**：
  1. 平台默认在 `assets/resource/base/model/ocr/` 统一采用 `OCR/ppocr_v6/small`，并在全部 OCR 锚点与目录匹配器中统一执行 **NFKD 变音剥离 + 去空白 + 小写归一化**。
  2. 若个别纯英文界面必须严格保留词间空格，可在 `assets/resource/en_us/model/ocr/` 叠加层中单独覆写 `ppocr_v4/en_us` 的 `rec.onnx` 与 `keys.txt`（第 95 行为 ASCII 空格）。

### 2.4 `AgentServer` 常驻进程导致跨任务状态残留
- **现象**：通过 MXU / MFAAvalonia 等通用 GUI 连续运行两次任务时，第二次沿用了上一次的计数、配置或运行缓存。
- **根因**：通用 GUI 宿主在整个会话期间复用同一个 `AgentServer` Python 子进程，不会在每次任务结束后重启进程。
- **解法**：所有任务在入口节点读取 `pipeline_override` 传入的当前参数并显式调用 `session.reset()`，严禁在模块级全局变量中累积未重置的跨任务状态。

### 2.5 Pipeline 叠加层数组字段整块替换与 `on_error` 限制
- **现象**：在语种覆盖层（`en_us/` 或 `zh_cn/`）仅覆写节点的部分属性时，若重定义了 `next` 列表，基础层 `base/` 的原 `next` 分支全部消失；或在 `on_error` 中配置 `[JumpBack]` 未按预期返回原节点。
- **根因**：MaaFramework 资源叠层对同节点名的顶层键执行整块替换，不合并数组字段；`[JumpBack]` 语义仅在 `next` 中生效，不适用于 `on_error`。
- **解法**：
  1. 语种覆写层仅覆写 `recognition.param.expected` 或特定 ROI/模板字段，尽量避免在覆写层重复声明完整 `next` 状态机流转。
  2. 瞬态弹窗处理统一写在 `next` 的 `[JumpBack]` 分支，且所有节点改动后执行 `uv run python scripts/verify_repo.py schemas pipelines` 校验无悬空引用。
