# GearFlow 应用内更新与发布

GearFlow 使用 [MyGo Updater](https://github.com/egoist/mygo/blob/v1.0.0-beta.10/docs/updates.md) 从公开的 [GitHub Releases](https://github.com/JerichoDing/GearFlow/releases) 获取稳定版。旧版用户需要手动安装一次带更新功能的版本。首次发布就要提供两个平台的清单，客户端才能在同版本时正确显示「已是最新版本」。

## 客户端

- 托盘和「设置 → 关于」均可检查更新。功能 ID 为 `update`，在「设置 → 快捷键」录制或清除，旧配置默认未绑定。
- 默认启动约 10 秒后检查，运行期间每天检查。更新窗口提供更新说明、跳过、稍后提醒、安装进度和重启选项。自动下载并安装默认关闭，开启后在下次启动使用新版。关闭自动检查会同时停止后台下载。
- 「关于」里的开关在保存设置后生效。更新窗口自身的选项由插件写入用户数据目录下的 `updater.json`，包括自动更新偏好、跳过的版本和上次成功检查时间。
- 有更新等待重启时，先保存或取消可见的设置草稿，等待 AI 回复结束或停止生成，再检查更新即可重新选择重启。重启前写入会话草稿，写入失败时可取消退出。
- 应用保留 `com.jericho.GearSys` 和旧数据目录。macOS 请将应用从 DMG 复制到可写位置。Windows x64 请将 `GearFlow.exe` 放进独立的可写文件夹。若下载时自动改名，退出后恢复文件名再打开，避免更新写入同目录的其他副本。
- 下载失败、签名错误或升级不可用时，从「关于 → 手动下载」获取安装文件。已发布的坏版本应发布更高版本修复。当前没有新版启动崩溃后的自动回退。

## 在 Mac 上本地签发

使用与 `mygo.json` 中公钥配对的 Ed25519 私钥。默认位置为 `~/Library/Application Support/GearFlow/update-keys/mygo-update.key`。本地脚本也接受环境变量 `MYGO_UPDATER_PRIVATE_KEY`。请保留安全的离线备份，避免替换这对密钥。丢失私钥会使旧客户端无法接受后续签名。私钥不应进入仓库、Release 或构建产物。

准备好项目配置中的 Developer ID Application 证书和 `GearFlow-Notary` 钥匙串凭据。选择一个高于已发布版本的版本号，例如下方的 `2.1.0`。如有 `CHANGELOG.md`，需包含对应的 `## 2.1.0` 节。没有该文件时脚本使用最近一次提交标题。

```sh
./scripts/package-updates.sh 2.1.0
go run ./cmd/verifyupdates 2.1.0 build/releases/2.1.0
(cd build/releases/2.1.0 && shasum -a 256 -c SHA256SUMS.txt)
```

脚本会向 Apple 提交 macOS 应用和磁盘映像进行公证。它不会创建 Git 标签或上传 GitHub Release。生成的版本目录已存在时会停止，以免混入旧文件。Windows 默认使用便携 EXE，更新包具有 Ed25519 签名。若需要 Windows 系统代码签名，另行配置 MyGo 的 `windows.certificate` 和签名工具。

在 GitHub 中为对应提交准备同版本的 `v2.1.0` 标签和草稿 Release。把版本目录下的全部文件一起上传，保留文件名。应有通用 DMG、`GearFlow.exe`、`SHA256SUMS.txt`、`update-darwin-universal.json`、`update-windows-amd64.json`、两个 `.tar.gz` 和清单引用的所有 `.delta`。全部文件就绪后再公开。稳定版设为 Latest，测试版标为预发布。增量包不可用时客户端会尝试全量包。

## GitHub Actions 可选配置

仅在决定由 CI 保管签名凭据时配置。入口为仓库 Settings → Secrets and variables → Actions → Repository secrets。保留本地签发时可跳过本节。工作流只在推送且以下必需项全部存在时执行正式发布。

| Secret | 内容 |
| --- | --- |
| `MYGO_UPDATER_PRIVATE_KEY` | 与内置公钥匹配的 `mygo-update.key` 文件内容，已经是 Base64 |
| `MACOS_CERTIFICATE` | 含私钥的 Developer ID Application 证书，P12 文件经 Base64 编码 |
| `MACOS_CERTIFICATE_PASSWORD` | P12 导出密码 |
| `APPLE_ID` | 用于公证的 Apple 账号 |
| `APPLE_TEAM_ID` | 与签名身份一致的开发团队 ID |
| `APPLE_APP_PASSWORD` | 用于公证的 App 专用密码 |
| `WINDOWS_CERTIFICATE` | 可选，含私钥的 Windows 代码签名 PFX 文件经 Base64 编码 |
| `WINDOWS_CERTIFICATE_PASSWORD` | 可选，对应的 PFX 密码 |

- 凭据不齐或手动运行时只生成 Actions 测试产物。macOS 采用临时签名，不公证。不会创建版本标签或发布 Release。
- 凭据齐全时，推送到 `main` 按最新稳定标签递增补丁号，推送 `vX.Y.Z` 可显式指定版本。检查、签名、公证或清单验证失败会阻止发布。CI 在草稿中核对资产后发布，带后缀的标签标记为预发布。重新运行不会覆盖已经公开的版本。
- 只有信任的提交应获得签名凭据。启用前检查主分支、发布标签和工作流的写入权限。参考 [MyGo GitHub Actions 配置](https://github.com/egoist/mygo/blob/v1.0.0-beta.10/docs/github-actions.md)。
