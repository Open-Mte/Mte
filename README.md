<p align="center">
  <img src="resources/icon.png" alt="MTE" width="128" height="128">
</p>

<h1 align="center">MTE</h1>

<p align="center"><strong>English</strong> · <a href="README.zh-CN.md">简体中文</a></p>

<p align="center">A lightweight, responsive native code editor for macOS, Windows, and Linux.</p>

<p align="center">
  <a href="mygo.json"><img src="https://img.shields.io/badge/MTE-0.1.0-4F6EF7" alt="MTE 0.1.0"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.3-00ADD8" alt="Go 1.27.3"></a>
  <a href="https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.14"><img src="https://img.shields.io/badge/MyGo-v1.0.0--beta.14-6E40C9" alt="MyGo v1.0.0-beta.14"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-GPLv3-blue" alt="GNU GPL v3.0"></a>
</p>

![MTE editing markup.go in the dark theme, with the Explorer, syntax highlighting, and minimap visible](assets/screenshots/mte-en.png)

## Quick start

Install [Go 1.27.3](https://go.dev/dl/) and run one of the following commands from the project root.

```sh
go run . .            # Open the current folder
go run . ./main.go    # Open main.go in its parent folder
go run .              # Restore the last workspace
```

## Highlights

- MTE uses Go and [MyGo](https://github.com/egoist/mygo) for a lightweight native interface without Node.js or a WebView.
- Folders load on demand. Path indexing and workspace search run in the background.
- Each tab keeps its own cursor, selection, scroll position, and undo history.
- Search includes unsaved edits. You can undo bulk replacements file by file.
- MTE checks for external changes before saving to avoid overwriting newer edits.

## Features

| Area | Features |
| --- | --- |
| Code editing | Syntax highlighting, multiple cursors, bracket matching, line and block comments, folding, word wrap, minimap |
| Text tools | Move, copy, sort, or deduplicate lines. Convert case and naming styles. Trim trailing whitespace. |
| Workspace | Drag and drop, recent files and folders, workspace restore, exclusion rules |
| Integrated terminal | Choose **View → Terminal** or press <kbd>Ctrl</kbd> + <kbd>&#96;</kbd> to toggle the terminal. Choose **Terminal → New Terminal** or add <kbd>Shift</kbd> to create a session. Split panes, search output, or open a terminal from a folder’s context menu. |
| File management | Create, copy, move, rename, or trash files and folders. Copy paths. |
| Previews | Single-click to preview, double-click to keep a tab open. Render Markdown, view images, edit SVG source. |
| Quick Open | Fuzzy file search, `:` line and column, `@` file symbols, `#` workspace symbols, `%` text search, `>` commands |
| Find and replace | Find in selection, cross-file replacement, path filters, whole words, regex, Preserve Case |
| Status bar | File size, line and column navigation, indentation detection and conversion, encoding, line endings, language mode |
| Git operations | Repository setup, split and inline diffs, staging, commits, branches, fetch, pull, push, sync |
| Repositories and history | Multiple repositories, worktrees, submodules, commit timeline, branch graph, historical diffs |
| Git changes | Click a gutter indicator to preview a change. Save the file to stage a block or select text and choose **Stage Selected Lines** from the context menu. |
| Merge conflicts | Open a file under **Merge Changes** to compare each conflict and accept the current change, the incoming change, or both. Save and confirm staging. |
| Local history | Right-click a file tab and choose **Show Local History** to compare and restore saved versions. MTE keeps up to 20 previous versions per file on this device, limited to 1 MiB each and 512 versions or 64 MiB in total. |
| Search and replace preview | Right-click a folder and choose **Find in Folder…**. The Search panel lets you recall or clear workspace searches and review each file’s diff before replacing. |
| Preferences | Display language, theme, font size, line numbers, user and workspace settings |

## Editing assistance

- Type two characters to suggest nearby words from the current document and keywords for the active language. Press `Ctrl+Space` to request suggestions, `Tab` or `Enter` to accept, or `Esc` to dismiss.
- Choose **Configure Snippets** in the command palette to add a prefix and template for the user or workspace. In `pair(${1:key}, ${2:value}, $1)$0`, both occurrences of `$1` update together. Type the prefix or choose **Insert Snippet**, then use `Tab` and `Shift+Tab` to move between fields. The cursor finishes at `$0`.
- Click a folder or file in the breadcrumbs to switch files, or a symbol to jump to its declaration. Expand **File Outline** in Explorer to filter and navigate symbols. Press `F12` or enter `#=Name` in Quick Open to find declarations with that exact name and case across the workspace.
- Hold `Cmd` (`Ctrl` on Windows and Linux) and click a name in the editor to find matching symbols, or click `main.go:42:7` in the terminal to open line 42, column 7.

You can turn these features off individually in Settings. They run without a language server.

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
