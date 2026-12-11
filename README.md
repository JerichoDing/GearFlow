# GearFlow

**A native desktop productivity assistant for macOS and Windows.**

[English](README.md) · [简体中文](README.zh-CN.md)

GearFlow brings application search, clipboard history, and AI conversations together in a keyboard-friendly desktop app built with [MyGo](https://github.com/egoist/mygo). The interface supports English, Simplified Chinese, and the system language.

## Features

- **Application search:** Find installed apps by localized name, English name, Chinese pinyin, or initials. Use the keyboard to select and launch a result.
- **Clipboard history:** Search and reuse copied text, links, images, and files. Favorite items, choose a bottom or right-side layout, and optionally paste directly into a supported editable target. Supported clipboard representations are preserved where available; arbitrary native formats are not.
- **AI conversations:** Connect to OpenAI, OpenRouter, local Ollama, or a custom OpenAI-compatible endpoint. Discover models or enter a model ID, manage local conversation history, and cancel requests.
- **macOS preferences:** Optionally allow AI to find and read supported local preferences and propose changes. Every write requires your confirmation and is checked before and after execution. This is not arbitrary shell or file access.
- **Custom shortcuts:** Configure individual shortcuts for search, clipboard, AI, settings, and quit. The menu bar or system tray also provides access to these features.

## Getting started

| Action | macOS default | Windows default |
| --- | --- | --- |
| Open application search | Double-tap Command | Alt+Space |
| Open clipboard history | Command+Shift+V | Ctrl+Shift+V |
| Open AI conversation | Press Tab in search, or select AI conversation | Press Tab in search, or select AI conversation |
| Open settings | Gear icon or menu bar | Gear icon or system tray |

In search, use the arrow keys and Enter to launch an app. Escape clears the query first, then closes the panel. In AI chat, press Command+Enter on macOS or Ctrl+Enter on Windows to send; Shift+Tab returns to search. AI has no global shortcut by default, but one can be configured in settings.

Configure an AI provider under **Settings → AI Services**. Enter a key if required, fetch the model list or provide a model ID, then save. Remote custom endpoints must use HTTPS; HTTP is allowed for loopback addresses such as `http://localhost:11434/v1`. The project does not provide an account, API key, or model quota.

On macOS, double-tapping Command and direct pasting into another app require Accessibility permission. If permission is unavailable, use the menu bar or a regular shortcut for search and paste clipboard items manually. Reading a protected preference may require Full Disk Access. GearFlow opens the appropriate system settings page when needed; permissions are granted by you, not automatically. Double Command and the local preference tools are macOS-only.

## Privacy and local data

Settings, clipboard history, and AI conversations are stored locally under `~/Library/Application Support/GearSys/` on macOS and under `GearSys/` in the user configuration directory on other systems. `GEARSYS_CONFIG_DIR` overrides the data directory for development; it does not change where credentials are stored.

API keys are stored separately in the system credential service (Keychain on macOS), keyed by API endpoint, rather than in the settings or conversation JSON. Local history files are not encrypted backups. Messages in the current conversation are sent to the configured AI provider, along with approved preference results when the optional tools are used.

Clipboard history skips content marked as concealed, temporary, or automatically generated. Recent history can be limited to 10–80 items; favorites are retained separately from clearing recent history. The representation data limit is 12 MiB per item and 48 MiB in total; serialized files may be larger.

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
GOOS=windows GOARCH=amd64 go build -o /tmp/GearFlow.exe .
GEARSYS_PREVIEW_DIR=/tmp/gearsys-previews go test -run 'TestViewPreviews|TestDesignPreviews|TestPermissionPreviews|TestLiveLanguageSwitch'
```

The AI HTTP tests use a local mock service, and preference-write tests use a mock executor. A cross-build does not by itself validate interaction on a Windows desktop.

## License

See [LICENSE](LICENSE).
