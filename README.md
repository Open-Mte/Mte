<p align="center">
  <img src="packaging/icon.png" alt="MTE" width="128" height="128">
</p>

<h1 align="center">MTE</h1>

<p align="center"><strong>English</strong> · <a href="README.zh-CN.md">简体中文</a></p>

<p align="center">A lightweight, responsive native code editor for macOS, Windows, and Linux.</p>

<p align="center">
  <a href="https://github.com/Open-Mte/Mte/releases/latest"><img src="https://img.shields.io/github/v/release/Open-Mte/Mte?label=MTE&color=4F6EF7" alt="MTE Latest Release"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.3%2B-00ADD8" alt="Go 1.27.3 or later"></a>
  <a href="https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.16"><img src="https://img.shields.io/badge/MyGo-v1.0.0--beta.16-6E40C9" alt="MyGo v1.0.0-beta.16"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-GPLv3-blue" alt="GNU GPL v3.0"></a>
</p>

![MTE editing markup.go in the dark theme, with the Explorer, syntax highlighting, and minimap visible](website/assets/screenshots/mte-en.png)

## Quick Start

Install [Go 1.27.3 or later](https://go.dev/dl/); the module selects Go 1.27.5 as its toolchain. Then apply the patch first:

```sh
go run ./cmd/prepare-mygo
```

After that, run any of the following commands from the project root to start MTE development and debugging.

```sh
go run . .            # Open the current directory
go run . ./main.go    # Open a file, using its directory as the workspace
go run .              # Restore the last workspace
```

## Highlights

- MTE uses Go and [MyGo](https://github.com/egoist/mygo) for a lightweight native interface without Node.js or a WebView.
- Folders load on demand. Path indexing and workspace search run in the background.
- Split views of a file share edits and undo history. Each pane keeps its own selection and scroll position.
- Search includes unsaved edits. You can undo bulk replacements file by file.
- MTE checks for external changes before saving to avoid overwriting newer edits.

## Features

| Area | Features |
| --- | --- |
| Code editing | Large-file editing and incremental syntax highlighting, multiple cursors, bracket matching, line and block comments, folding, word wrap, minimap; word and keyword completion, snippets with linked placeholders; line move, copy, sort, deduplicate, case and naming style conversion, trailing whitespace trim; document, selection, and format/fix-on-save via external formatters or LSP |
| Language services | Auto-detection and switching for local LSP servers (including TypeScript/Vue bridging) with completion, hover, signature help, semantic tokens, inlay hints, symbol highlights, go to definition/type definition/references, inline Peek, rename, and code actions; diagnostic hover cards, Problems panel, and multi-channel Output panel |
| Navigation and search | Quick Open (fuzzy file search, `:` line/column, `@` file symbols, `#` workspace symbols, `%` text, `>` commands), breadcrumbs, file outline (sorting and filtering), same-name declaration lookup, back/forward, and go to last edit location; file, selection, and folder find and replace, search history, path filters, whole words, regex, case preservation, cross-file replace diff preview, and per-file undo |
| Workspace and files | Drag and drop, recent files and folders, live file watching, exclusion rules, Workspace Trust, multi-window and session restore (tabs, drafts, and layout); multi-select explorer actions, file comparison, auto-reveal active file, untitled files, create/copy/move/rename/trash, copy paths, save as, auto save, and external-change checks; local history timeline (diff, restore, and recover deleted files) |
| Workbench and previews | Split editor groups, dockable views, secondary sidebar, horizontal and vertical layouts; pinned tabs, reopen closed tabs, reusable preview tabs, Markdown rendering, image previews, SVG source editing; status bar (file size, line/column, indentation detection and conversion, encoding, line endings, language mode) |
| Git source control | Repository init, staging, commits, branches, fetch/pull/push/sync, auto-fetch, multiple repositories, worktrees, submodules, persisted change list sorting/views, and built-in credential/SSH prompts; inline and side-by-side diffs (with collapsible unchanged regions and image previews), gutter markers, line or hunk staging and reverting, three-way merge conflict editor; inline and status-bar Blame, commit timeline, branch graph, commit detail cards, and historical diffs |
| Integrated terminal | Multiple sessions, split panes with resizable list, Shell profiles and default shell, launch in any project folder, one-shot command execution with exit codes, output search, and clickable file links to a line and column |
| CLI and system integration | Cross-platform `mte` CLI with PATH installation supporting file/folder launch, line/column goto, two-file diff, new/reused windows, wait mode, and stdin; OS context menu integration and file type associations |
| Preferences and updates | Display language, built-in and custom color themes, font size, line numbers, key bindings, custom language extensions, categorized user and workspace settings, and in-app automatic updates |

## Build and test

MTE supports macOS 13+, Windows 10/11, and Linux with GTK 4.14+ on x64 and ARM64. [go.mod](go.mod) pins the MyGo CLI. Build output goes to `build/`.

```sh
go tool mygo build -skip-dmg -skip-installer  # Build for the current system
go tool mygo dev                              # Reload on file changes
go test ./...                                 # Run all tests
go test -race ./...                           # Check for data races
go tool mygo vet .                            # Check native UI code
```

## Acknowledgments

- [MyGo](https://github.com/egoist/mygo)
- [Visual Studio Code](https://github.com/microsoft/vscode)
- [Material Icon Theme](https://github.com/material-extensions/vscode-material-icon-theme)

## License

MTE is licensed under the [GNU General Public License v3.0](LICENSE) (`GPL-3.0-only`).
