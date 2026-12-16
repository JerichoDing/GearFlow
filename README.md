# GearFlow

**A native desktop productivity assistant for macOS and Windows.**

[English](README.md) · [简体中文](README.zh-CN.md)

GearFlow brings application search, clipboard history, and AI conversations together in a keyboard-friendly desktop app built with [MyGo](https://github.com/egoist/mygo). The interface supports English, Simplified Chinese, and the system language.

## Features

- **Application search:** Find installed apps by localized name, English name, Chinese pinyin, or initials. Use the keyboard to select and launch a result.
- **Clipboard history:** Search and reuse copied text, links, images, and files. Favorite items, choose a bottom or right-side layout, and optionally paste directly into a supported editable target. Supported clipboard representations are preserved where available; arbitrary native formats are not.
- **AI conversations:** Connect to OpenAI, OpenRouter, local Ollama, or a custom OpenAI-compatible endpoint. Discover models or enter a model ID, manage local conversation history, and cancel requests.
- **macOS preferences:** Optionally allow AI to find and read supported local preferences and propose changes. Every write requires your confirmation and is checked before and after execution. This is not arbitrary shell or file access.
- **Custom shortcuts:** Configure individual shortcuts for search, clipboard, AI, settings, checking for updates, and quit. The menu bar or system tray also provides access to these features.

## Command center

The default scope searches apps and built-in commands. An empty query prioritizes pinned, recent and frequently used apps. Type `/` to see commands or select a scope beside the input. Clipboard items and chats appear only in their respective scopes.

| Input | Action |
| --- | --- |
| `/clip design` | Search clipboard content or sources and press Enter to reuse an item |
| `/chat release` | Search titles and messages and press Enter to resume a chat |
| `/settings`, `/shortcuts` | Open settings or the shortcut editor |
| `/drawer`, `/ai`, `/refresh` | Open the clipboard drawer, open AI, or refresh apps |

Press **Command+K / Ctrl+K** in search or the drawer for actions. Pin an app or chat, copy a path, preview an item, edit a copy, paste plain text or switch to a compact list. You have about ten seconds to undo an individual deletion. If GearFlow cannot verify the original input, it leaves the content on the clipboard and prompts you to paste manually.

Translation, summary, rewriting and code explanation actions append to the current draft. Review it and send manually. Chats support streaming, stopping, retrying, regenerating and copying code. Retries disable local tools to avoid repeated writes. Testing a connection sends `Reply with OK.` to the selected model and may incur charges.

## Getting started

| Action | macOS default | Windows default |
| --- | --- | --- |
| Open application search | Double-tap Command | Alt+Space |
| Open clipboard history | Command+Shift+V | Ctrl+Shift+V |
| Open AI conversation | Press Tab in search, or select AI conversation | Press Tab in search, or select AI conversation |
| Open settings | Gear icon or menu bar | Gear icon or system tray |

In search, use the arrow keys and Enter to launch an app. Escape clears the query first, then closes the panel. In AI chat, press Command+Enter on macOS or Ctrl+Enter on Windows to send; Shift+Tab returns to search. AI has no global shortcut by default, but one can be configured in settings.

Click the model name in the conversation header to open service settings. Enter adds a line break. Failed replies show the error, settings and retry together above the input. Retrying preserves your next draft. If a provider explicitly rejects tools or streaming, GearFlow tries without the rejected option and remembers a successful choice until you change the endpoint, model, local tools setting or restart. Partial streams are never replayed automatically.

Configure an AI provider under **Settings → AI Services**. Enter a key if required, fetch the model list or provide a model ID, then save. Remote custom endpoints must use HTTPS; HTTP is allowed for loopback addresses such as `http://localhost:11434/v1`. The project does not provide an account, API key, or model quota.

On macOS, double-tapping Command and direct pasting into another app require Accessibility permission. If permission is unavailable, use the menu bar or a regular shortcut for search and paste clipboard items manually. Reading a protected preference may require Full Disk Access. GearFlow opens the appropriate system settings page when needed; permissions are granted by you, not automatically. Double Command and the local preference tools are macOS-only.

## Privacy and local data

Settings, clipboard history, and AI conversations are stored locally under `~/Library/Application Support/GearSys/` on macOS and under `GearSys/` in the user configuration directory on other systems. `GEARSYS_CONFIG_DIR` overrides the data directory for development; it does not change where credentials are stored.

API keys are stored separately in the system credential service (Keychain on macOS), keyed by API endpoint, rather than in the settings or conversation JSON. Local history files are not encrypted backups. Messages in the current conversation are sent to the configured AI provider, along with approved preference results when the optional tools are used.

Clipboard history skips content marked as concealed, temporary, or automatically generated. Recent history can be limited to 10–80 items; favorites are retained separately from clearing recent history. The representation data limit is 12 MiB per item and 48 MiB in total; serialized files may be larger.

Pause capture from the drawer menu or exclude exact app names or full paths in settings, separated by commas. Source detection relies on the foreground app and can be inaccurate. Pause capture before copying sensitive data. Set expiry to zero to disable automatic cleanup. Favorites never expire.

App usage and unsent drafts are stored locally in `usage.json` and `drafts.json`. The `.bak` files mirror the latest successful snapshot, including cleared history. If a file is damaged, open **Settings → Permissions**, confirm recovery or a reset, then restart. GearFlow keeps the damaged original with a timestamped `.damaged-` suffix. It may contain private information. Copied diagnostics include only the OS, architecture, Go version and event counts for this run.

## In-app updates

Choose **Check for Updates** from the tray or **Settings → About**. You can assign a shortcut in Settings. GearFlow checks at launch and daily by default. Automatic downloads and installation are opt-in. Updates take effect on the next launch. About also links to the latest release for manual downloads.

Older builds require one manual installation of an update-enabled release. On macOS, copy the app to a writable application directory. On Windows, keep the name `GearFlow.exe` in its own writable folder.

## Automated releases

With signing configured, pushes to `main` increment the patch number. Explicit tags such as `v2.1.0` select a version. Prereleases like `v2.1.0-rc.1` stay outside the stable feed. After desktop checks, notarization and signature verification, the workflow publishes the DMG, portable EXE, update archives, manifests and checksums to [GitHub Releases](https://github.com/JerichoDing/GearFlow/releases). Manual runs and runs missing required credentials produce test artifacts only. See [local builds and CI setup](docs/updates.md).

## Build from source

The project declares **Go 1.27.3** in `go.mod` and uses MyGo `v1.0.0-beta.10`. With a compatible Go toolchain installed:

```sh
GOTOOLCHAIN=auto go run .
```

To isolate local settings and history during development:

```sh
GEARSYS_CONFIG_DIR=/tmp/gearsys-dev-data GOTOOLCHAIN=auto go run .
```

Build a local package:

```sh
GOTOOLCHAIN=auto go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.10 build -skip-notarize
```

Build Windows x64, without an installer:

```sh
go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.10 build -platform windows/amd64 -skip-installer
```

The Windows executable is written to `build/windows-amd64/GearFlow.exe`. Omit `-skip-installer` on a build machine with NSIS (`makensis`) to build an installer.

The macOS configuration specifies a Developer ID signing identity. Developers without that certificate can use `build -skip-notarize -sign -` for an ad hoc local build; changing the signing identity may require adding the app to Accessibility permissions again. For a signed and notarized universal DMG, configure the `GearFlow-Notary` keychain profile and run `./scripts/release-macos.sh` on a suitably configured Mac. Release artifacts are placed in `build/releases/`.

GearFlow retains the `com.jericho.GearSys` bundle ID and `GearSys` data directory for compatibility with earlier versions. Quit the old app before starting GearFlow.

## Development checks

```sh
go test ./...
go test -race ./...
GEARFLOW_STRESS=1 go test -v -run TestCenterInteractionLatency
GOOS=windows GOARCH=amd64 go build -o /tmp/GearFlow.exe .
GEARSYS_PREVIEW_DIR=/tmp/gearsys-previews go test -run 'TestViewPreviews|TestDesignPreviews|TestPermissionPreviews|TestLiveLanguageSwitch'
```

The AI HTTP tests use a local mock service, and preference-write tests use a mock executor. A cross-build does not by itself validate interaction on a Windows desktop.

## License

See [LICENSE](LICENSE).
