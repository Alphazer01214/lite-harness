状态：当前实现

# Computer Tool

Computer Tool 提供 `computer` Capability，封装桌面控制与浏览器控制。

## 工具

| 方法 | Tool 名 | 说明 |
|---|---|---|
| `computer.info` | 返回全部 Tool 定义 |
| `computer.screenshot` | `computer_screenshot` | 截取屏幕、窗口或区域 |
| `computer.screen_info` | `computer_screen_info` | 屏幕尺寸、虚拟桌面、光标与 DPI |
| `computer.mouse` | `computer_mouse` | 移动、点击、拖拽、滚轮 |
| `computer.keyboard` | `computer_keyboard` | 输入文本、按键或组合键 |
| `computer.window_list` | `computer_window_list` | 枚举顶层窗口 |
| `computer.window_focus` | `computer_window_focus` | 还原并聚焦窗口 |
| `computer.browser_launch` | `browser_launch` | 启动独立浏览器实例 |
| `computer.browser_connect` | `browser_connect` | 连接已有 DevTools 端点 |
| `computer.browser_navigate` | `browser_navigate` | 导航并等待页面就绪 |
| `computer.browser_snapshot` | `browser_snapshot` | 返回页面文本与可交互元素 ref |
| `computer.browser_click` | `browser_click` | 按 ref、选择器或坐标点击 |
| `computer.browser_type` | `browser_type` | 聚焦元素并输入文本 |
| `computer.browser_press` | `browser_press` | 发送按键或组合键 |
| `computer.browser_eval` | `browser_eval` | 执行 JavaScript 表达式 |
| `computer.browser_screenshot` | `browser_screenshot` | 截取页面 |
| `computer.browser_close` | `browser_close` | 结束浏览器会话 |

## 启用

插件随 Host 自动启动，并提供 `computer` Capability。
Tools 通过动态发现把 `computer` 纳入工具目录，Agent 可直接看到桌面与浏览器工具。

如需隐藏全部桌面与浏览器工具，在插件中心的 Tools 设置中取消勾选 `computer`。

## 配置

配置读取插件目录下的 `config.json`，缺失时使用默认值。

| 键 | 默认 | 说明 |
|---|---|---|
| `inline_screenshots` | `true` | 截图作为图片附件进入工具结果 |
| `save_screenshots` | `true` | 截图落盘到 `data/screenshots` |
| `screenshot_max_width` | `1600` | 截图最大宽度，超出时等比缩小 |
| `screenshot_retention` | `100` | 保留的截图文件数 |
| `browser_path` | 空 | Chrome 或 Edge 可执行文件路径 |
| `browser_profile_dir` | 空 | 浏览器 profile 目录，默认 `data/browser-profile` |
| `browser_headless` | `false` | 默认无头启动 |
| `browser_launch_timeout_ms` | `20000` | 启动浏览器与连接的超时 |
| `browser_command_timeout_ms` | `30000` | 单条浏览器命令的超时 |

## 平台

桌面控制支持 Windows 和 macOS。

Windows 使用 GDI 截屏、`SendInput` 键鼠、`EnumWindows` 窗口枚举。
macOS 使用 CoreGraphics、ApplicationServices 和 CGEvent；截图通过系统 `screencapture` 完成。
macOS 实现面向 macOS 13 及以上版本，当前在 macOS 26 完成桌面冒烟验证。

其他平台仍可加载插件，但桌面方法返回 `platform_unsupported`。
浏览器控制基于 Chrome DevTools Protocol，不依赖桌面 API，可在非 Windows 构建使用。

窗口截图取窗口当前的屏幕区域。窗口被其他窗口遮挡时，截到的是可见内容。

## 结果与多模态

截图工具返回 `content`、`is_error`、`truncated`、`meta` 和 `files`。

`files` 是 `image/png` 附件，Agent 会将其写入 Tool message。视觉模型可直接读取图片。
非视觉模型会收到文字说明，附件在请求前被移除。

桌面截图可能等比缩小。`computer_screenshot` 在 `content` 和 `meta` 中给出图像到屏幕的映射。
使用图像坐标调用 `computer_mouse` 时传 `from_screenshot=true`，插件会换算回虚拟屏幕像素。

截图附件会随会话保留，长会话会累积上下文与存储。可关闭 `inline_screenshots` 只保留落盘文件。
连续两次截图字节完全相同时，第二次不再附带图片，`meta.duplicate=true`，`content` 会说明画面未变化。
检查已保存的截图请用 `file_read`：它会把图片作为附件返回，不需要浏览器或预览窗口。

浏览器工具的推荐流程：

1. `browser_launch` 或 `browser_connect`。
2. `browser_navigate`。
3. `browser_snapshot` 获取 `e1` 这类 ref。
4. `browser_click` 或 `browser_type` 使用 ref。
5. 页面变化后重新 `browser_snapshot`。

`browser_launch` 使用独立 profile，用户已有浏览器的登录态不共享。
`browser_connect` 默认新建标签页，不接管用户当前标签页。

## 安全

`computer` 能力可以读取屏幕并向系统注入输入。只应在可信会话中启用。

macOS 需要屏幕录制权限和辅助功能权限。权限不足时返回 `permission_denied`。
权限归属于启动插件的宿主进程，请在系统设置中为该宿主授权。

`sandbox` 插件可以按 `capability=computer`、`method` 或 `tool` 规则拦截调用。

`browser_eval` 允许在受控页面执行任意 JavaScript。

## 非职责

不提供视频录制、音频采集、剪贴板读写和跨设备控制。
不负责审批策略，审批由 `sandbox` 插件决定。
