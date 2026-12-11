# GearFlow

**适用于 macOS 和 Windows 的原生桌面效率助手。**

[English](README.md) · [简体中文](README.zh-CN.md)

GearFlow 基于 [MyGo](https://github.com/egoist/mygo) 构建，将应用搜索、剪贴板历史和 AI 会话整合到一个支持键盘操作的桌面应用中。界面支持英文、简体中文和跟随系统语言。

## 功能

- **应用搜索：**通过本地化名称、英文名称、中文拼音或首字母查找已安装的应用，并用键盘选择和启动。
- **剪贴板历史：**搜索、收藏和复用复制过的文本、链接、图片和文件。支持底部横排或右侧竖排布局，也可选择直接粘贴到受支持的可编辑控件。在可用时保留受支持的剪贴板格式，但不会保留所有原生格式。
- **AI 会话：**连接 OpenAI、OpenRouter、本机 Ollama 或自定义 OpenAI 兼容服务；可获取模型列表或手动输入模型 ID，管理本机会话历史并取消请求。
- **macOS 偏好设置：**可选地允许 AI 查找和读取受支持的本机偏好，并提出修改建议。每次写入都需要你确认，并在写入前后进行检查；这不授予任意执行命令或访问文件的权限。
- **自定义快捷键：**可分别配置搜索、剪贴板、AI、设置和退出的快捷键，也可从菜单栏或系统托盘访问。

## 快速开始

| 操作 | macOS 默认方式 | Windows 默认方式 |
| --- | --- | --- |
| 打开应用搜索 | 双击 Command | Alt+Space |
| 打开剪贴板历史 | Command+Shift+V | Ctrl+Shift+V |
| 打开 AI 会话 | 在搜索中按 Tab，或选择「AI 会话」 | 在搜索中按 Tab，或选择「AI 会话」 |
| 打开设置 | 齿轮图标或菜单栏 | 齿轮图标或系统托盘 |

在搜索中使用方向键和 Enter 启动应用。Escape 先清空搜索，再关闭面板。AI 会话中按 Command+Enter（macOS）或 Ctrl+Enter（Windows）发送，按 Shift+Tab 返回搜索。AI 默认没有全局快捷键，可在设置中配置。

在「设置 → AI 服务」配置服务商。按需输入密钥，获取模型列表或手动填写模型 ID，然后保存。远程自定义服务地址必须使用 HTTPS；回环地址可使用 HTTP，例如 `http://localhost:11434/v1`。本项目不提供账号、API Key 或模型额度。

macOS 上，双击 Command 和向其他应用直接粘贴需要辅助功能权限。未授权时仍可通过菜单栏或普通快捷键打开搜索，也可手动粘贴剪贴板内容。读取受保护的偏好设置时可能需要完全磁盘访问。GearFlow 会在需要时打开对应的系统设置页面，由你自行授权。双击 Command 和本机偏好工具仅支持 macOS。

## 隐私与本机数据

设置、剪贴板历史和 AI 会话保存在本机：macOS 使用 `~/Library/Application Support/GearSys/`，其他系统使用用户配置目录下的 `GearSys/`。开发时可通过 `GEARSYS_CONFIG_DIR` 覆盖数据目录；此选项不改变凭据的存储位置。

API Key 按服务地址分别保存在系统凭据服务中（macOS 使用钥匙串），不写入设置或会话 JSON。本机历史文件不是加密备份。当前会话的消息会发送给配置的 AI 服务商；启用可选的偏好工具时，获准读取的结果也会发送给该服务。

剪贴板历史会跳过标记为密码、临时或自动生成的内容。最近历史数量可设置为 10–80 条；清空最近历史不会清除收藏。剪贴板表示数据上限为单条 12 MiB、总计 48 MiB；序列化后的文件可能更大。

## 从源码构建

项目在 `go.mod` 中声明 **Go 1.27.3**，并使用 MyGo `v1.0.0-beta.10`。安装兼容的 Go 工具链后运行：

```sh
GOTOOLCHAIN=auto go run .
```

开发时可隔离本机设置和历史：

```sh
GEARSYS_CONFIG_DIR=/tmp/gearsys-dev-data GOTOOLCHAIN=auto go run .
```

构建本机开发包：

```sh
GOTOOLCHAIN=auto go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.10 build -skip-notarize
```

构建不包含安装向导的 Windows x64 版本：

```sh
go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.10 build -platform windows/amd64 -skip-installer
```

Windows 可执行文件位于 `build/windows-amd64/GearFlow.exe`。在安装了 NSIS（`makensis`）的构建机上去掉 `-skip-installer`，可同时生成安装向导。

macOS 配置指定了 Developer ID 签名身份。没有该证书的开发者可使用 `build -skip-notarize -sign -` 进行临时签名的本地构建；签名身份改变后，可能需要重新将应用加入辅助功能权限列表。如需签名并公证通用 DMG，请在配置好开发环境的 Mac 上设置 `GearFlow-Notary` 钥匙串凭据，然后运行 `./scripts/release-macos.sh`。发布产物位于 `build/releases/`。

为兼容旧版本，GearFlow 保留了 `com.jericho.GearSys` Bundle ID 和 `GearSys` 数据目录。启动 GearFlow 前请先退出旧版应用。

## 开发验证

```sh
go test ./...
go test -race ./...
GOOS=windows GOARCH=amd64 go build -o /tmp/GearFlow.exe .
GEARSYS_PREVIEW_DIR=/tmp/gearsys-previews go test -run 'TestViewPreviews|TestDesignPreviews|TestPermissionPreviews|TestLiveLanguageSwitch'
```

AI HTTP 测试使用本机模拟服务，偏好写入测试使用模拟执行器。交叉构建通过并不代表已在 Windows 桌面完成交互验证。

## 许可证

见 [LICENSE](LICENSE)。
