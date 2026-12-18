<p align="center">
  <img src="resources/icon.png" alt="MTE" width="128" height="128">
</p>

<h1 align="center">MTE</h1>

<p align="center"><a href="README.md">English</a> · <strong>简体中文</strong></p>

<p align="center">一款面向本地项目的轻量原生代码编辑器。</p>

<p align="center">
  <a href="mygo.json"><img src="https://img.shields.io/badge/MTE-0.1.0-4F6EF7" alt="MTE 0.1.0"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.3-00ADD8" alt="Go 1.27.3"></a>
  <a href="https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.14"><img src="https://img.shields.io/badge/MyGo-v1.0.0--beta.14-6E40C9" alt="MyGo v1.0.0-beta.14"></a>
  <a href="#平台"><img src="https://img.shields.io/badge/macOS-13%2B-555" alt="macOS 13 及以上"></a>
  <a href="#平台"><img src="https://img.shields.io/badge/Windows-10%20%7C%2011-0078D4" alt="Windows 10 和 11"></a>
  <a href="#平台"><img src="https://img.shields.io/badge/Linux-GTK%204.14%2B-555" alt="Linux GTK 4.14 及以上"></a>
</p>

<p align="center">
  <a href="#功能">功能</a> ·
  <a href="#设置">设置</a> ·
  <a href="#快捷键">快捷键</a> ·
  <a href="#命令行">命令行</a> ·
  <a href="#从源代码构建">从源代码构建</a> ·
  <a href="#开发">开发</a>
</p>

![MTE 深色主题下的编辑界面，左侧为资源管理器，中间是带语法高亮的 markup.go，右侧为代码缩略图](assets/screenshots/mte-zh-CN.png)

## 概述

MTE 用 Go 编写，界面布局参考 VS Code。窗口、文件树、编辑器和 Git 差异视图都使用 [MyGo](https://github.com/egoist/mygo) 的原生组件，无需 Node.js、浏览器或 WebView。

默认情况下，在文件树中单击文件即可预览，标签页上的文件名会显示为斜体。继续浏览时，MTE 会复用这个标签页。双击文件名或标签页即可保留它。对于可编辑的文本文件，开始编辑或手动保存也能保留标签页。保存未修改的文本时，MTE 不会重写文件。

## 功能

| 方面 | 能力 |
| --- | --- |
| 工作区 | 拖入文件或文件夹，展开目录时才读取子项。可拖动分隔线调整侧边栏宽度，也可隐藏或刷新侧边栏 |
| 图片预览 | 单击图片即可按比例查看。支持 PNG、JPEG、GIF 首帧、静态 WebP、BMP 和 SVG。SVG 可切换到源码编辑 |
| Markdown 预览 | 在文件树中右键单击 `.md` 或 `.markdown` 文件，选择「预览」。预览包含未保存的修改，支持相对路径引用的工作区图片。点击右上角「编辑源码」返回编辑 |
| 编辑 | 多光标、括号配对、行注释、代码折叠和自动换行。每个标签页独立保留光标、选区、滚动位置和撤销历史 |
| 语法高亮 | 根据文件名和首行识别语言，也可手动切换语言或使用纯文本模式 |
| 文件内查找 | 在编辑器右上角查看匹配数，按回车或 Shift+回车跳转到下一处或上一处。点击左侧箭头展开替换，支持区分大小写、全字匹配、正则表达式和仅在选区内查找 |
| 工作区搜索 | 按文件分组显示匹配项，可按路径筛选、搜索已打开的文件或跨文件替换。用方向键选择结果，按回车跳到匹配位置 |
| 状态栏 | 查看当前内容按所选编码保存后的大小，点击行列号跳转，切换缩进、编码、换行符和语言 |
| Git | 初始化仓库，并排或行内查看差异，暂存、取消暂存、放弃更改和提交。支持创建、切换和发布分支，以及提取、拉取、推送和同步 |

**工作区搜索包含尚未保存的修改。** Git 差异只反映已保存的内容。在 Git 仓库中，保存文件后打开「源代码管理」即可检查改动。各平台的按键见[快捷键](#快捷键)。

<details>
<summary>使用源代码管理</summary>

- 资源管理器用较浅的灰色显示被 Git 忽略的文件和目录名称，仍可展开目录和打开文件。保存 `.gitignore` 或刷新文件树后，颜色随规则更新。
- 打开「源代码管理」后，如果有多个仓库或关联工作树（worktree），可从「存储库」树选择主仓库、关联工作树、嵌套仓库或已初始化的 Git 子模块。每行显示分支名，分离 HEAD 时显示对应标签或短提交号。悬停可查看完整路径。
- 如果 Git 忽略了工作区内的某个目录，「存储库」也会隐藏该目录下的子仓库和关联工作树。保存 `.gitignore` 后列表自动更新。在外部修改忽略规则、添加或移除仓库后，切回 MTE 的「源代码管理」面板会自动刷新列表。
- 切换存储库会切换更改列表、提交目标和时间线。每个工作树单独保留提交草稿，资源管理器仍显示原工作区。
- 点击「工作区更改」标题栏右侧的图标，在平铺列表和目录树之间切换。默认平铺显示文件及所在目录。树形视图会合并只有一个子目录的路径，各分组可独立展开或折叠目录。
- 单击文件查看差异。悬停在文件上，点击「+」暂存或「−」取消暂存。分组标题上的按钮可批量操作。冲突文件需手动解决并逐个确认暂存。
- 在消息框输入说明，按 <kbd>⌘Enter</kbd>（macOS）或 <kbd>Ctrl+Enter</kbd>（Windows、Linux）提交暂存区。暂存区为空时，会先询问是否暂存列表中的所有更改并提交，包括未跟踪文件。提交失败时保留消息和已暂存内容。
- 右键选择「放弃更改」并确认后，已跟踪文件恢复到暂存区版本，未跟踪的普通文件移到系统回收站或废纸篓。
- 点击面板或状态栏中的分支名可创建或切换本地分支。「…」菜单提供远程操作。同步会先快进拉取，成功后再推送。分支已分叉时会停止，保留本地提交。
- 在「时间线」中查看提交历史和分支图。可切换「所有分支」与「当前分支」，点击定位按钮回到当前提交，或在列表底部加载更多。悬停在提交上可查看作者、时间、完整提交 ID 和分支、标签名称。
- 点击提交展开更改文件树，再点文件查看该提交与父提交的差异。首个提交与空树比较，合并提交默认与第一个父提交比较，可通过行末按钮选择其他父提交。历史差异只读取 Git 内的版本，不受当前编辑和暂存区影响。

远程操作使用已配置的 HTTP(S) 或 SSH 凭据。MTE 不执行本地 Git 钩子。需要运行钩子、签名或使用自定义过滤器（如 Git LFS）时，请在终端操作。

</details>

## 设置

点击顶部搜索框右侧的设置图标，或按 <kbd>⌘,</kbd>（macOS）或 <kbd>Ctrl+,</kbd>（Windows、Linux）打开设置。可按名称、说明或配置键搜索，使用漏斗按钮筛选已修改项，点击「重置」恢复继承值。

- 在「用户」→「常用设置」→「界面语言」中选择「跟随系统」（默认）、简体中文或 English。用户配置项 `workbench.displayLanguage` 的对应值为 `system`、`zh-Hans` 和 `en`。界面立即切换，macOS 文件选择器中的部分系统文字会在重启 MTE 后更新。
- 「颜色主题」默认跟随系统。可在「常用设置」或「工作台」中手动选择浅色或深色，重启后保留选择。主题立即应用于编辑器、Git 差异、设置弹窗、状态栏选择框和「转到行」等界面。
- **用户**设置适用于所有工作区。**工作区**设置仅覆盖当前文件夹的同名选项。
- 在「文件 → 忽略目录」中添加、编辑或移除 glob 模式。规则立即应用于资源管理器、快速打开和工作区搜索，已打开的文件仍可编辑。配置项 `files.exclude` 按模式合并用户和工作区设置，值为 `false` 可取消继承的规则。例如 `"**/cache": true` 隐藏各级缓存目录，`"!node_modules/@types": true` 可单独显示根目录依赖中的类型定义。
- 启动和切换工作区时会自动加载设置。用户配置保存到[配置目录](#平台)中的 `settings.json`，工作区配置按文件夹路径分别保存在 `workspaces/` 下。
- 字体、自动换行、行号和缩进默认值会作用于已打开的编辑器。文件编码、首次换行和默认语言用于之后打开的文件，不会批量重写已有文件。

<details>
<summary>在状态栏调整当前文件的缩进、编码、换行符和语言</summary>

点击状态栏中的选项，输入关键词筛选，按回车确认或 Esc 取消。设置只作用于当前文件。

- **缩进**可选空格或制表符，宽度为 1–8 列，也可从内容重新检测。「更改制表符显示大小」保留当前缩进类型，MyGo 使用相同的列数显示制表符和输入缩进。转换现有行的缩进或裁剪尾随空格后，均可一步撤销。
- **编码**菜单中的「通过编码重新打开」会从磁盘重新读取文件，「通过编码保存」会立即写入磁盘。MTE 自动识别 UTF-8、UTF-8 BOM 和带 BOM 的 UTF-16 LE/BE，也支持手动选择 GBK、GB18030、Big5 和 Windows 1252。保存为 UTF-16 时会写入 BOM。
- **换行符**可统一为 LF、CRLF 或 CR，保存时写入磁盘。单行文件也会将所选格式用于新插入的换行。
- **语言**可按名称或扩展名搜索。切换语言会立即更新高亮，文件名和内容保持不变。

</details>

<details>
<summary>文件大小与保存保护</summary>

打开和保存单个文件的上限均为 **8 MiB**。标签页上的圆点表示有修改需要手动保存。关闭标签页、切换工作区或退出时，可选择「保存」「不保存」或「取消」。

位图预览最多支持 33,554,432 像素。Markdown 预览不会自动下载远程图片。

保存时默认保留编码、换行符和文件权限。MTE 先写入同目录的临时文件，再核对磁盘上的原文件。检测到外部修改或目标编码无法表示某个字符时，MTE 会停止保存，保留编辑区内容和磁盘文件。如需保留两版，请先复制编辑区内容，再重新打开文件。

</details>

<details>
<summary>工作区搜索与 Git 差异范围</summary>

- 侧栏默认搜索正文，忽略大小写。输入框内可切换区分大小写、全字匹配和正则表达式（按行使用 Go 正则语法）。可在标题栏的「更多搜索操作」中切换为文件名或路径搜索。
- 点击搜索框下方的「…」可限定只搜打开的编辑器，或用 `*.go, src`、`**/test/**` 等模式包含或排除文件。正文搜索和顶部 `%` 搜索都会列出同一行的多处匹配，最多显示 300 条。读取磁盘时仅搜索不超过 8 MiB 的 UTF-8 文本。
- 点击搜索框左侧箭头展开替换，可替换单个匹配项、一个文件或全部结果。正则替换支持 `$1` 等捕获组。确认后每个文件可单独撤销，保存时才写入磁盘。结果超过 300 条时请先缩小范围再批量替换。
- 编辑器和工作区的替换框右侧都有「保留大小写」按钮（AB）。开启后，输入 `dog` 会将 `cat`、`Cat`、`CAT` 分别替换为 `dog`、`Dog`、`DOG`。查找框的「区分大小写」仍单独控制匹配范围。
- 文件树和搜索始终跳过符号链接及 `.git`，默认还隐藏 `.svn`、`.hg`、`.jj`、`.DS_Store`、`Thumbs.db` 和 `node_modules`。搜索与快速打开默认还跳过 `vendor`、`.venv`、`__pycache__`、`dist`、`build`、`target`、`out` 和 `.next` 目录，不解析 `.gitignore`。
- 已暂存的更改比较 `HEAD` 与暂存区，未暂存的更改比较暂存区与磁盘文件。差异预览仅支持 UTF-8 文本，每侧上限为 8 MiB。
- 时间线保留所选仓库的提交关系。子模块的更改需在对应的子仓库中查看。直接打开仓库子目录时，文件列表仅显示该目录及其子目录内的更改。若暂存区还包含列表外的文件，MTE 会停止提交。创建或切换分支、拉取和同步需选中仓库根目录。

</details>

## 快捷键

点击顶部搜索框，或按 <kbd>⌘P</kbd>（macOS）或 <kbd>Ctrl+P</kbd>（Windows、Linux）打开「快速打开」。可按文件名或相对路径模糊查找，使用方向键选择文件，回车打开。输入 `main.go:25:3` 可在打开文件时定位到第 25 行第 3 列。

在同一输入框中输入前缀即可切换模式。删除前缀可返回文件搜索，按 Esc 取消。

- **`>` 命令**　输入 `>` 或按 <kbd>⇧⌘P</kbd>（Windows 和 Linux 使用 <kbd>Ctrl+Shift+P</kbd>）显示当前可用的命令。可按中文名称、英文关键词或分类搜索，如 `>自动换行`、`>toggle line comment` 或 `>Git`。点击命令或用方向键选中后按回车执行。涉及未保存内容或破坏性操作时保留原有确认步骤。
- **`%` 工作区文本**　输入 `%关键词` 搜索当前工作区的文件内容，包括尚未保存的修改。结果显示高亮片段、文件路径和行列号。点击结果或用方向键选择后按回车，即可跳到匹配的起始位置。
- **`:` 行列号**　输入 `:25:3` 可跳转到当前文件的第 25 行第 3 列。点击状态栏的行列号或按 <kbd>Ctrl+G</kbd> 会预填 `:`。按 Esc 取消预览。
- **`@` 当前文件符号**　输入 `@` 列出当前文件的符号，包括尚未保存的声明。输入 `@start` 按名称筛选，或用 `@Service.Start` 区分同名方法。方向键预览位置，点击或回车跳转，Esc 返回原位置。
- **`#` 工作区符号**　无需先打开文件。用 `#start` 模糊查找名称，或用 `#Service.Start` 查找指定类型的方法。结果列出所属类型、相对路径和行列号。点击结果或用方向键选择后按回车，即可打开文件并定位到声明。已打开的文件使用当前编辑内容和语言设置，其余文件沿用 `%` 的搜索范围和大小限制。

Go 文件通过语法树识别符号。JavaScript、TypeScript、Python 等语言使用本地声明规则，复杂的跨行声明可能无法识别。Markdown 支持标题，JSON、YAML 和 TOML 支持常见配置键。

| 操作 | macOS | Windows 和 Linux |
| --- | --- | --- |
| 打开文件 | ⌘O | Ctrl+O |
| 打开文件夹 | ⇧⌘O | Ctrl+Shift+O |
| 资源管理器 | ⇧⌘E | Ctrl+Shift+E |
| 切换侧边栏 | ⌘B | Ctrl+B |
| 按文件名或路径查找 | ⌘P | Ctrl+P |
| 显示并运行命令 | ⇧⌘P | Ctrl+Shift+P |
| 搜索工作区内容 | ⇧⌘F | Ctrl+Shift+F |
| 展开工作区替换 | 在搜索侧栏按 ⇧⌘H | Ctrl+Shift+H |
| 切换搜索详细信息（焦点在搜索框内） | ⇧⌘J | Ctrl+Shift+J |
| 文件内查找 | ⌘F | Ctrl+F |
| 替换 | ⌥⌘F | Ctrl+H |
| 切换保留大小写（替换框已展开） | ⌥⌘P | Alt+P |
| 转到行 | ⌃G | Ctrl+G |
| 源代码管理 | ⇧⌘G | Ctrl+Shift+G |
| 选中下一个相同文本 | ⌘D | Ctrl+D |
| 切换行注释 | ⌘/ | Ctrl+/ |
| 撤销 | ⌘Z | Ctrl+Z |
| 重做 | ⇧⌘Z | Ctrl+Shift+Z 或 Ctrl+Y |
| 保存 | ⌘S | Ctrl+S |
| 关闭当前标签页 | ⌘W | Ctrl+W |
| 打开设置 | ⌘, | Ctrl+, |
| 关闭设置或当前下拉菜单 | Esc | Esc |

## 平台

三个桌面平台都可构建 x64（`amd64`）和 ARM64（`arm64`）版本。下表使用 `<arch>` 表示对应架构。

| 平台 | 系统要求 | 构建产物 | 配置目录 |
| --- | --- | --- | --- |
| macOS | macOS 13 或更高版本 | `build/darwin-<arch>/MTE.app` | `~/Library/Application Support/MTE` |
| Windows | Windows 10 或 11 | `build/windows-<arch>/MTE.exe` | `%APPDATA%\MTE` |
| Linux | GTK 4.14 或更高版本 | `build/linux-<arch>/mte` | `$XDG_CONFIG_HOME/MTE`，默认 `~/.config/MTE` |

macOS 使用系统菜单栏。Windows 和 Linux 可按 <kbd>Alt</kbd> 或 <kbd>F10</kbd> 打开主菜单。文件树和 Git 面板的右键菜单可在系统文件管理器中定位文件。

源代码管理需要系统提供 `git` 命令。浏览文件、编辑和搜索无需 Git。

## 命令行

安装 [Go](https://go.dev/dl/) 1.27.3 后，在项目根目录任选一条命令运行 MTE。

```sh
go run .              # 恢复上次打开的工作区目录
go run . .            # 打开当前目录
go run . ./internal   # 打开指定文件夹
go run . ./main.go    # 打开文件，以所在目录作为工作区
```

未指定路径时，MTE 会恢复上次的工作区目录。首次启动或上次目录已失效时，默认打开当前目录。若当前目录是用户主目录或磁盘根目录，则保留空工作区。

关闭所有标签页后，可在欢迎页右侧的「最近打开」中重新打开文件和文件夹。记录按路径去重，最多保留 20 条，保存在本机[配置目录](#平台)中的 `history.json`。在 macOS 上，也可右键点击 Dock 中的 MTE 图标查看最近项目。

有记录时，列表下方会显示「清除历史记录」。点击后，右栏显示「暂无历史记录」，MTE 的 Dock 最近项目也会清空。清除记录会保留文件和上次打开的工作区目录。

## 从源代码构建

项目在 [go.mod](go.mod) 中固定了 MyGo v1.0.0-beta.14 和配套命令行工具，无需单独安装 MyGo。

```sh
go tool mygo build -skip-dmg -skip-installer  # 构建当前系统和架构的应用
go tool mygo build -platform darwin/universal -skip-dmg
go tool mygo build -platform windows/amd64,windows/arm64 -skip-installer
go tool mygo build -platform linux/amd64,linux/arm64
```

macOS 通用应用位于 `build/darwin-universal/MTE.app`。Windows 可直接启动对应架构的 `MTE.exe`，Linux 可运行 `mte`。启动后，可用「文件」→「打开文件夹…」选择工作区。

## 开发

```sh
go tool mygo dev              # 启动开发模式，文件变更时自动重载
go test ./...                 # 运行全部测试
go test -race ./...           # 检查数据竞争
go tool mygo vet .            # 检查原生界面代码
```

| Go 包 | 职责 |
| --- | --- |
| [main](main.go) | 应用入口、窗口、侧边栏、标签页、编辑器和状态栏 |
| [internal/workspace](internal/workspace) | 读取目录、管理文件、应用排除规则、搜索和替换 |
| [internal/pathutil](internal/pathutil) | 核对文件路径和实际名称，区分不同文件系统的大小写规则 |
| [internal/textfile](internal/textfile) | 编码转换、文件读写和外部修改检测 |
| [internal/symbols](internal/symbols) | 识别代码声明、文档标题和配置键 |
| [internal/replacecase](internal/replacecase) | 替换文本时保留原文的大小写形式 |
| [internal/gitview](internal/gitview) | 发现仓库，读取状态、差异和历史，处理暂存、提交、分支和远程操作 |
| [internal/settings](internal/settings) | 读写用户设置、工作区设置和最近打开的记录 |
| [internal/loc](internal/loc) | 提供中英文界面文案和本地化错误消息 |

文件和文件夹图标来自 [Material Icon Theme](https://github.com/material-extensions/vscode-material-icon-theme) 5.41.0，遵循该主题的 [MIT 许可证](resources/material-icon-theme-LICENSE.txt)。
