<p align="center">
  <img src="resources/icon.png" alt="MTE" width="128" height="128">
</p>

<h1 align="center">MTE</h1>

<p align="center">一款面向本地项目的轻量原生代码编辑器。</p>

<p align="center">
  <a href="mygo.json"><img src="https://img.shields.io/badge/MTE-0.1.0-4F6EF7" alt="MTE 0.1.0"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.3-00ADD8" alt="Go 1.27.3"></a>
  <a href="https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.14"><img src="https://img.shields.io/badge/MyGo-v1.0.0--beta.14-6E40C9" alt="MyGo v1.0.0-beta.14"></a>
  <a href="#平台"><img src="https://img.shields.io/badge/macOS-13%2B-555" alt="macOS 13 及以上"></a>
</p>

<p align="center">
  <a href="#功能">功能</a> ·
  <a href="#设置">设置</a> ·
  <a href="#快捷键">快捷键</a> ·
  <a href="#命令行">命令行</a> ·
  <a href="#从源代码构建">从源代码构建</a> ·
  <a href="#开发">开发</a>
</p>

## 概述

MTE 用 Go 编写，界面布局参考 VS Code。窗口、文件树、编辑器和 Git 差异视图都使用 [MyGo](https://github.com/egoist/mygo) 的原生组件，无需 Node.js、浏览器或 WebView。

在文件树中单击文件即可预览，标签页上的文件名会显示为斜体。继续浏览时，MTE 会复用这个标签页。双击文件名、双击标签页或开始编辑，都能保留当前标签页。

## 功能

| 方面 | 能力 |
| --- | --- |
| 工作区 | 拖入文件或文件夹，展开目录时才读取子项。可拖动分隔线调整侧边栏宽度，也可隐藏或刷新侧边栏 |
| 编辑 | 多光标、括号配对、行注释、代码折叠和自动换行。每个标签页独立保留光标、选区、滚动位置和撤销历史 |
| 语法高亮 | 根据文件名和首行识别语言，也可手动切换语言或使用纯文本模式 |
| 文件内查找 | 查找和替换，支持区分大小写、整词匹配、正则表达式和仅在选区内查找 |
| 工作区搜索 | 按文件名、相对路径或正文查找。用方向键选择结果，按回车跳到匹配位置 |
| 状态栏 | 查看当前内容按所选编码保存后的大小，点击行列号跳转，切换缩进、编码、换行符和语言 |
| Git | 按已暂存和未暂存分组，显示分支、文件状态和增删行数。支持并排和行内两种只读视图，可查看未跟踪、已删除或重命名的文件 |

**工作区搜索包含尚未保存的修改。** Git 差异只反映已保存的内容。在 Git 仓库中，先按 <kbd>⌘S</kbd> 保存，再按 <kbd>⇧⌘G</kbd> 打开「源代码管理」，就能检查刚才的改动。

## 设置

点击顶部搜索框右侧的设置图标，或按 <kbd>⌘,</kbd> 打开统一设置弹窗。可按名称、说明或配置键搜索，使用漏斗按钮筛选已修改项，点击「重置」恢复继承值。

- 在「常用设置」或「工作台」的「颜色主题」中选择浅色、深色（默认）或跟随系统。主题立即应用于编辑器、Git 差异、设置弹窗、状态栏选择框和「转到行」等界面。
- **用户**设置适用于所有工作区。**工作区**设置仅覆盖当前文件夹的同名选项。
- 设置会自动保存，启动和切换工作区时自动加载。macOS 下，用户配置位于 `~/Library/Application Support/MTE/settings.json`，工作区配置按文件夹路径分别存放在同目录的 `workspaces/` 下。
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

保存时默认保留编码、换行符和文件权限。MTE 先写入同目录的临时文件，再核对磁盘上的原文件。检测到外部修改或目标编码无法表示某个字符时，MTE 会停止保存，保留编辑区内容和磁盘文件。如需保留两版，请先复制编辑区内容，再重新打开文件。

</details>

<details>
<summary>工作区搜索与 Git 差异范围</summary>

- 工作区搜索按字面匹配，忽略大小写，最多显示 300 条结果。正文搜索每行只显示第一处匹配，读取磁盘时仅搜索不超过 8 MiB 的 UTF-8 文本。
- 文件树和搜索都会跳过符号链接及 `.git`。搜索还会跳过 `node_modules`、`vendor`、`.venv`、`__pycache__`、`dist`、`build`、`target`、`out` 和 `.next`，不解析 `.gitignore`。
- 已暂存的更改比较 `HEAD` 与暂存区，未暂存的更改比较暂存区与磁盘文件。差异预览仅支持 UTF-8 文本，每侧上限为 8 MiB。
- Git 视图只显示当前目录及其子目录内的更改，忽略子模块。可手动刷新差异或打开工作区文件。视图只读，暂存、提交和回退需在外部完成。

</details>

## 快捷键

| 操作 | macOS | 操作 | macOS |
| --- | --- | --- | --- |
| 打开文件 | <kbd>⌘O</kbd> | 打开文件夹 | <kbd>⇧⌘O</kbd> |
| 资源管理器 | <kbd>⇧⌘E</kbd> | 切换侧边栏 | <kbd>⌘B</kbd> |
| 按文件名或路径查找 | <kbd>⌘P</kbd> | 搜索工作区内容 | <kbd>⇧⌘F</kbd> |
| 文件内查找 | <kbd>⌘F</kbd> | 替换 | <kbd>⌥⌘F</kbd> |
| 转到行 | <kbd>⌃G</kbd> | 源代码管理 | <kbd>⇧⌘G</kbd> |
| 选中下一个相同文本 | <kbd>⌘D</kbd> | 切换行注释 | <kbd>⌘/</kbd> |
| 撤销 | <kbd>⌘Z</kbd> | 重做 | <kbd>⇧⌘Z</kbd> |
| 保存 | <kbd>⌘S</kbd> | 关闭当前标签页 | <kbd>⌘W</kbd> |
| 打开设置 | <kbd>⌘,</kbd> | 关闭设置或当前下拉菜单 | <kbd>Esc</kbd> |

## 平台

| 平台 | 系统要求 | 构建产物 |
| --- | --- | --- |
| macOS（Apple 芯片） | macOS 13 或更高版本 | `build/darwin-arm64/MTE.app` |

查看差异需要系统提供 `git` 命令。浏览文件、编辑和搜索无需 Git。

## 命令行

安装 [Go](https://go.dev/dl/) 1.27.3 后，在项目根目录任选一条命令运行 MTE。

```sh
go run .              # 打开当前目录
go run . ./internal   # 打开指定文件夹
go run . ./main.go    # 打开文件，以所在目录作为工作区
```

## 从源代码构建

项目在 [go.mod](go.mod) 中固定了 MyGo v1.0.0-beta.14 和配套命令行工具，无需单独安装 MyGo。

```sh
go tool mygo build -skip-dmg     # 仅构建 macOS 应用
open build/darwin-arm64/MTE.app  # 在 Apple 芯片 Mac 上启动
```

从访达启动后，可用「文件」→「打开文件夹…」选择工作区。

## 开发

```sh
go tool mygo dev              # 启动开发模式，文件变更时自动重载
CGO_ENABLED=0 go test ./...   # 运行全部测试
go test -race ./...           # 检查数据竞争
go tool mygo vet .            # 检查原生界面代码
```

| Go 包 | 职责 |
| --- | --- |
| [main](main.go) | 应用入口、窗口、侧边栏、标签页、编辑器和状态栏 |
| [internal/workspace](internal/workspace) | 读取目录，搜索文件路径和正文 |
| [internal/textfile](internal/textfile) | 编码转换、文件读写和外部修改检测 |
| [internal/gitview](internal/gitview) | 读取 Git 状态，获取差异两侧的文本 |

文件和文件夹图标来自 [Material Icon Theme](https://github.com/material-extensions/vscode-material-icon-theme) 5.41.0，遵循该主题的 [MIT 许可证](resources/material-icon-theme-LICENSE.txt)。
