<p align="center">
  <img src="resources/icon.png" alt="MTE" width="128" height="128">
</p>

<h1 align="center">MTE</h1>

<p align="center"><strong>English</strong> · <a href="README.zh-CN.md">简体中文</a></p>

<p align="center">A lightweight native code editor for local projects.</p>

<p align="center">
  <a href="mygo.json"><img src="https://img.shields.io/badge/MTE-0.1.0-4F6EF7" alt="MTE 0.1.0"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.3-00ADD8" alt="Go 1.27.3"></a>
  <a href="https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.14"><img src="https://img.shields.io/badge/MyGo-v1.0.0--beta.14-6E40C9" alt="MyGo v1.0.0-beta.14"></a>
  <a href="#platforms"><img src="https://img.shields.io/badge/macOS-13%2B-555" alt="macOS 13 or later"></a>
  <a href="#platforms"><img src="https://img.shields.io/badge/Windows-10%20%7C%2011-0078D4" alt="Windows 10 and 11"></a>
  <a href="#platforms"><img src="https://img.shields.io/badge/Linux-GTK%204.14%2B-555" alt="Linux with GTK 4.14 or later"></a>
</p>

<p align="center">
  <a href="#features">Features</a> ·
  <a href="#settings">Settings</a> ·
  <a href="#keyboard-shortcuts">Keyboard shortcuts</a> ·
  <a href="#command-line">Command line</a> ·
  <a href="#build-from-source">Build from source</a> ·
  <a href="#development">Development</a>
</p>

![MTE editing markup.go in the dark theme, with the Explorer, syntax highlighting, and minimap visible](assets/screenshots/mte-en.png)

## Overview

MTE is written in Go and has a layout inspired by VS Code. It uses native [MyGo](https://github.com/egoist/mygo) components for the window, file tree, editor, and Git diff viewer. It runs without Node.js, a browser, or a WebView.

By default, a single click in the file tree opens a preview tab with the file name in italics. MTE reuses this tab as you browse. Double-click the file name or the tab to keep it open. For editable text files, you can also start typing or press Save. Saving an unchanged file keeps the tab open without rewriting the file.

## Features

| Area | What you can do |
| --- | --- |
| Workspace | Drag files or folders into the window. MTE reads each directory as you expand it. Drag the divider to resize the sidebar. You can also hide or refresh the sidebar. |
| Image preview | Click an image to preview it at its original aspect ratio. MTE supports PNG, JPEG, the first frame of a GIF, static WebP, BMP, and SVG. You can also edit SVG source. |
| Markdown preview | Right-click a `.md` or `.markdown` file in Explorer and choose **Preview**. The preview includes unsaved edits and loads workspace images from relative paths. Click **Edit Source** in the upper right to return to the editor. |
| Editing | Use multiple cursors, bracket matching, line comments, code folding, and word wrap. Each tab keeps its own cursor, selection, scroll position, and undo history. |
| Syntax highlighting | MTE detects the language from the file name and first line. You can choose another language or switch to plain text. |
| Find in file | See the match count in the upper right. Press Enter or Shift+Enter to move to the next or previous match. Click the arrow on the left to show the replacement field. Search options include case sensitivity, whole words, regular expressions, and the current selection. |
| Workspace search | Browse matches grouped by file, filter by path, search only open files, or replace across files. Use the arrow keys to select a result and press Enter to jump to it. |
| Status bar | Check how large the file would be in the selected encoding. Click the line and column numbers to jump to a position, or change indentation, encoding, line endings, and language. |
| Git | Initialize repositories, review side-by-side or inline diffs, stage, unstage, discard, and commit changes. Create, switch, and publish branches, or fetch, pull, push, and sync. |

**Workspace search includes unsaved edits.** Git diffs reflect saved content only. Save your files and open **Source Control** to review changes in a Git repository. See [Keyboard shortcuts](#keyboard-shortcuts) for each platform.

<details>
<summary>Using Source Control</summary>

- Explorer dims files and folders that Git ignores. You can still expand the folders and open the files. Save `.gitignore` or refresh the file tree to update the colors.
- If the workspace has multiple repositories or linked worktrees, use the **Repositories** tree in **Source Control** to select the main repository, a linked worktree, a nested repository, or an initialized submodule. Each row shows the branch name. With a detached HEAD, it shows a tag or a short commit ID. Hover over a row to see the full path.
- **Repositories** hides repositories and linked worktrees under directories that Git ignores in the workspace. Saving `.gitignore` updates the list. If you change ignore rules or add or remove a repository outside MTE, return to **Source Control** to refresh the list.
- The selected repository determines which changes and history you see and where you commit. Each worktree keeps its own draft commit message. Explorer continues to show the original workspace.
- Click the icon on the right of **Workspace Changes** to switch between a flat list and a tree. The default list shows each file alongside its directory. The tree collapses a chain of single-child directories into one row. Expand or collapse folders independently in each group.
- Click a file to review its diff. Hover over a file and click **+** to stage it or **−** to unstage it. The buttons in each group header act on the whole group. Resolve conflicts manually and confirm staging for each conflicted file.
- Enter a message and press <kbd>⌘Enter</kbd> on macOS or <kbd>Ctrl+Enter</kbd> on Windows and Linux to commit staged changes. If nothing is staged, MTE asks whether to stage and commit all listed changes, including untracked files. If the commit fails, MTE keeps the message and staged changes.
- Right-click a file, choose **Discard Changes…**, and confirm. MTE restores tracked files to their staged versions and moves untracked regular files to the system Trash or Recycle Bin.
- Click the branch name in the panel or status bar to create or switch local branches. Open the **…** menu for remote operations. **Sync Changes…** pulls with fast-forward only, then pushes if the pull succeeds. If the branches have diverged, sync stops and keeps your local commits.
- **Timeline** shows the commit history and branch graph. Switch between **All Branches** and **Current Branch**, use **Go to Current Commit**, or load more commits at the bottom. Hover over a commit to see its author, timestamp, full ID, branches, and tags.
- Click a commit to expand its file tree, then click a file to compare it with its parent version. MTE compares the first commit with an empty tree and merge commits with their first parent by default. Use the button at the end of the row to choose another parent. Historical diffs use only the versions stored in Git, so current edits and staged changes have no effect on them.

Remote operations use your configured HTTP(S) or SSH credentials. MTE skips local Git hooks. Use a terminal for operations that require hooks, signing, or custom filters such as Git LFS.

</details>

## Settings

Click the settings icon to the right of the top search box, or press <kbd>⌘,</kbd> on macOS or <kbd>Ctrl+,</kbd> on Windows and Linux. Search by name, description, or configuration key. Use the filter button to show only modified settings and **Reset** to restore the inherited value.

- Under **User → Common Settings → Display Language**, choose **Follow System** (the default), **简体中文**, or **English**. The corresponding values for `workbench.displayLanguage` are `system`, `zh-Hans`, and `en`. The interface switches immediately. Some system text in macOS file dialogs updates after you restart MTE.
- **Color Theme** follows the system by default. Choose **Light** or **Dark** under **Common Settings** or **Workbench** to keep that theme across restarts. The editor, Git diffs, Settings dialog, status bar menus, and Go to Line picker update immediately.
- **User** settings apply to all workspaces. **Workspace** settings override the corresponding user settings for the current folder.
- Under **Files → Exclude Files and Folders**, add, edit, or remove glob patterns. Changes take effect immediately in Explorer, Quick Open, and workspace search. You can still edit files that are already open. MTE merges user and workspace entries in `files.exclude` by pattern. Set a pattern to `false` to disable an inherited rule. For example, `"**/cache": true` hides cache directories at every level, and `"!node_modules/@types": true` reveals type definitions in the root `node_modules` directory.
- MTE loads settings at startup and when you switch workspaces. It stores user settings in `settings.json` in the [configuration directory](#platforms) and keeps separate settings for each workspace path under `workspaces/`.
- Font size, word wrap, line numbers, and indentation defaults apply to open editors. The default encoding, initial line ending, and fallback language apply to files you open later. Changing these defaults leaves existing files on disk untouched.

<details>
<summary>Change indentation, encoding, line endings, or language for the current file</summary>

Click an option in the status bar and type to filter the list. Press Enter to confirm or Esc to cancel. These options apply only to the current file.

- **Indentation** — Choose spaces or tabs, set a width of 1–8 columns, or detect indentation from the file. **Change Tab Display Size** keeps your current choice of spaces or tabs. MyGo uses the same width for displayed tabs and indentation as you type. Converting existing indentation or trimming trailing whitespace takes one undo step per operation.
- **Encoding** — **Reopen with Encoding** reloads the file from disk. **Save with Encoding** writes it immediately. MTE detects UTF-8 with or without a byte order mark (BOM) and UTF-16 LE or BE with a BOM. You can also select GBK, GB18030, Big5, or Windows 1252. MTE writes a BOM when saving as UTF-16.
- **Line endings** — Choose LF, CRLF, or CR to normalize line endings on save. In single-line files, the selected format also applies to new line breaks.
- **Language** — Search by name or extension. Switching languages updates highlighting immediately and leaves the file name and contents unchanged.

</details>

<details>
<summary>File size limits and save safeguards</summary>

MTE opens and saves files up to **8 MiB** each. A dot on a tab marks unsaved edits. When you close a tab, switch workspaces, or quit, you can choose **Save**, **Don’t Save**, or **Cancel**.

Bitmap previews support up to 33,554,432 pixels. Markdown previews never download remote images automatically.

By default, MTE preserves the encoding, line endings, and file permissions. It writes a temporary file in the same directory and checks the original on disk before replacing it. If another application has changed the file or the selected encoding cannot represent a character, MTE cancels the save and preserves both the editor contents and the file on disk. To keep both versions, copy your edits before reopening the file.

</details>

<details>
<summary>Workspace search and Git diff scope</summary>

- The sidebar searches file contents and ignores case by default. Use the controls in the search box to match case, match whole words, or enable regular expressions. MTE applies Go regular expressions one line at a time. To search file names or paths, open **More Search Actions** in the header.
- Click **…** below the search box to search only open editors or include and exclude files with patterns such as `*.go, src` or `**/test/**`. Both sidebar text search and `%` in Quick Open list multiple matches per line and show up to 300 results. When reading from disk, MTE searches only UTF-8 text files up to 8 MiB.
- Click the arrow to the left of the search box to replace a single match, all matches in one file, or all results. Regular expression replacements support capture groups such as `$1`. After you confirm, you can undo changes separately in each file. MTE writes the changes to disk when you save. If there are more than 300 matches, narrow the search before replacing all.
- Both the editor and workspace replacement fields have a **Preserve Case** button (AB). With it enabled, replacing `cat` with `dog` changes `cat`, `Cat`, and `CAT` to `dog`, `Dog`, and `DOG` respectively. **Match Case** independently controls which occurrences the search finds.
- The file tree and search always skip symbolic links and `.git`. By default, they also hide `.svn`, `.hg`, `.jj`, `.DS_Store`, `Thumbs.db`, and `node_modules`. Search and Quick Open also skip the `vendor`, `.venv`, `__pycache__`, `dist`, `build`, `target`, `out`, and `.next` directories by default. They do not use `.gitignore` to filter results.
- Staged diffs compare `HEAD` with the index. Unstaged diffs compare the index with files on disk. Diff previews support UTF-8 text up to 8 MiB per side.
- The timeline shows commit relationships in the selected repository. Open a submodule’s repository to review its changes. If you open a subfolder of a repository, the changes list covers only that folder and its descendants. MTE blocks the commit if the index also contains files outside this list. Select the repository root to create or switch branches, pull, or sync.

</details>

## Keyboard shortcuts

Click the top search box or press <kbd>⌘P</kbd> on macOS or <kbd>Ctrl+P</kbd> on Windows and Linux to open **Quick Open**. Type part of a file name or relative path for a fuzzy search. Use the arrow keys to select a file and press Enter to open it. Enter `main.go:25:3` to open `main.go` at line 25, column 3.

Use a prefix in the same box to change modes. Remove the prefix to return to file search. Press Esc to cancel.

- **`>` Commands** — Type `>` or press <kbd>⇧⌘P</kbd> on macOS or <kbd>Ctrl+Shift+P</kbd> on Windows and Linux to list available commands. Search by command name, keyword, or category. Try `>word wrap`, `>toggle line comment`, or `>Git`. Click a command or select it with the arrow keys and press Enter. Commands keep their usual confirmation prompts for unsaved work and destructive actions.
- **`%` Workspace text** — Type `%keyword` to search file contents, including unsaved edits. Each result shows a highlighted excerpt, file path, line, and column. Click a result or select it and press Enter to jump to the start of the match.
- **`:` Line and column** — Enter `:25:3` to go to line 25, column 3 in the current file. Click the line and column numbers in the status bar or press <kbd>Ctrl+G</kbd> to start with `:` already filled in. Press Esc to cancel the preview.
- **`@` File symbols** — Type `@` to list symbols in the current file, including unsaved declarations. Filter by name with `@start` or distinguish methods with the same name using `@Service.Start`. Use the arrow keys to preview a location, click or press Enter to jump there, or press Esc to return to your original position.
- **`#` Workspace symbols** — Browse declarations without opening files first. Type `#start` for a fuzzy name search or `#Service.Start` to find a method on a specific type. Results show the enclosing type, relative path, line, and column. Click a result or select it and press Enter to open the file at the declaration. MTE uses the current text and language of open files. Other files follow the same search scope and size limits as `%`.

MTE uses Go’s syntax tree to find Go symbols. For JavaScript, TypeScript, Python, and other languages, it uses local rules that can miss complex multiline declarations. It also recognizes Markdown headings and common configuration keys in JSON, YAML, and TOML.

| Action | macOS | Windows and Linux |
| --- | --- | --- |
| Open file | ⌘O | Ctrl+O |
| Open folder | ⇧⌘O | Ctrl+Shift+O |
| Show Explorer | ⇧⌘E | Ctrl+Shift+E |
| Toggle sidebar | ⌘B | Ctrl+B |
| Find by file name or path | ⌘P | Ctrl+P |
| Show and run commands | ⇧⌘P | Ctrl+Shift+P |
| Search workspace contents | ⇧⌘F | Ctrl+Shift+F |
| Show the workspace replace field | ⇧⌘H in the search sidebar | Ctrl+Shift+H |
| Toggle search details with the search box focused | ⇧⌘J | Ctrl+Shift+J |
| Find in file | ⌘F | Ctrl+F |
| Replace in file | ⌥⌘F | Ctrl+H |
| Toggle Preserve Case with the replace field open | ⌥⌘P | Alt+P |
| Go to line | ⌃G | Ctrl+G |
| Show Source Control | ⇧⌘G | Ctrl+Shift+G |
| Add next occurrence to selection | ⌘D | Ctrl+D |
| Toggle line comment | ⌘/ | Ctrl+/ |
| Undo | ⌘Z | Ctrl+Z |
| Redo | ⇧⌘Z | Ctrl+Shift+Z or Ctrl+Y |
| Save | ⌘S | Ctrl+S |
| Close current tab | ⌘W | Ctrl+W |
| Open Settings | ⌘, | Ctrl+, |
| Close Settings or the active dropdown | Esc | Esc |

## Platforms

MTE builds for x64 (`amd64`) and ARM64 (`arm64`) on all three desktop platforms. Replace `<arch>` with the target architecture.

| Platform | Requirements | Build output | Configuration directory |
| --- | --- | --- | --- |
| macOS | macOS 13 or later | `build/darwin-<arch>/MTE.app` | `~/Library/Application Support/MTE` |
| Windows | Windows 10 or 11 | `build/windows-<arch>/MTE.exe` | `%APPDATA%\MTE` |
| Linux | GTK 4.14 or later | `build/linux-<arch>/mte` | `$XDG_CONFIG_HOME/MTE`, defaulting to `~/.config/MTE` |

On macOS, MTE uses the system menu bar. On Windows and Linux, press <kbd>Alt</kbd> or <kbd>F10</kbd> to open the main menu. Right-click a file in Explorer or the Git panel to reveal it in the system file manager.

Source Control requires the `git` command. You can browse, edit, and search files without Git.

## Command line

Install [Go](https://go.dev/dl/) 1.27.3 and run any of these commands from the project root.

```sh
go run .              # Restore the last workspace folder
go run . .            # Open the current directory
go run . ./internal   # Open a specific folder
go run . ./main.go    # Open a file and use its parent folder as the workspace
```

With no path argument, MTE restores the last workspace folder. On first launch, or if that folder is no longer available, MTE opens the current directory. If that directory is your home directory or the root of a volume, MTE starts with an empty workspace.

Close all tabs to see **Recent** on the right of the welcome page. Click an entry to reopen a file or folder. MTE stores up to 20 unique paths in `history.json` in the local [configuration directory](#platforms). On macOS, you can also right-click the MTE icon in the Dock to see recent items.

When the list has entries, click **Clear History** below it to clear the list and MTE’s recent items in the Dock. The panel then reads **No recent files or folders**. Your files and the last workspace folder are preserved.

## Build from source

[go.mod](go.mod) pins MyGo v1.0.0-beta.14 and its CLI. Go runs the pinned tool directly, so you can skip a separate MyGo installation.

```sh
go tool mygo build -skip-dmg -skip-installer  # Build for the current OS and architecture
go tool mygo build -platform darwin/universal -skip-dmg
go tool mygo build -platform windows/amd64,windows/arm64 -skip-installer
go tool mygo build -platform linux/amd64,linux/arm64
```

The universal macOS app is at `build/darwin-universal/MTE.app`. On Windows, launch `MTE.exe` for your architecture. On Linux, run `mte`. Choose **File → Open Folder…** to select a workspace.

## Development

```sh
go tool mygo dev              # Reload automatically when files change
go test ./...                 # Run all tests
go test -race ./...           # Check for data races
go tool mygo vet .            # Check native UI code
```

| Go package | Responsibilities |
| --- | --- |
| [main](main.go) | App entry point, window, sidebar, tabs, editor, and status bar |
| [internal/workspace](internal/workspace) | Directory listing, file operations, exclusions, search, and replace |
| [internal/pathutil](internal/pathutil) | Path comparison and on-disk names across file systems with different case rules |
| [internal/textfile](internal/textfile) | Encoding conversion, file I/O, and detection of external changes |
| [internal/symbols](internal/symbols) | Code declarations, document headings, and configuration keys |
| [internal/replacecase](internal/replacecase) | Preserving capitalization in replacement text |
| [internal/gitview](internal/gitview) | Repository discovery, status, diffs, history, staging, commits, branches, and remote operations |
| [internal/settings](internal/settings) | User settings, workspace settings, and recent history |
| [internal/loc](internal/loc) | English and Simplified Chinese interface text and localized error messages |

File and folder icons come from [Material Icon Theme](https://github.com/material-extensions/vscode-material-icon-theme) 5.41.0 and are distributed under its [MIT license](resources/material-icon-theme-LICENSE.txt).
