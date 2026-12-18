<p align="center">
  <img src="resources/icon.png" alt="MTE" width="128" height="128">
</p>

<h1 align="center">MTE</h1>

<p align="center"><a href="README.md">English</a> · <strong>简体中文</strong></p>

<p align="center">一款轻量、响应迅速的原生代码编辑器，支持 macOS、Windows 和 Linux。</p>

<p align="center">
  <a href="mygo.json"><img src="https://img.shields.io/badge/MTE-0.1.0-4F6EF7" alt="MTE 0.1.0"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.3-00ADD8" alt="Go 1.27.3"></a>
  <a href="https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.14"><img src="https://img.shields.io/badge/MyGo-v1.0.0--beta.14-6E40C9" alt="MyGo v1.0.0-beta.14"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-GPLv3-blue" alt="GNU GPL v3.0"></a>
</p>

![MTE 深色主题下的编辑界面，左侧为资源管理器，中间是带语法高亮的 markup.go，右侧为代码缩略图](assets/screenshots/mte-zh-CN.png)

## 快速开始

安装 [Go 1.27.3](https://go.dev/dl/)，在项目根目录任选一条命令启动 MTE。

```sh
go run . .            # 打开当前目录
go run . ./main.go    # 打开文件，以所在目录作为工作区
go run .              # 恢复上次的工作区
```

## 特点

- 用 Go 和 [MyGo](https://github.com/egoist/mygo) 构建轻量原生界面，无需 Node.js 或 WebView。
- 目录按需加载，路径索引和工作区搜索在后台运行。
- 每个标签页独立保留光标、选区、滚动位置和撤销历史。
- 搜索包含未保存的修改，批量替换可逐文件撤销。
- 保存前检查文件是否被外部修改，避免覆盖新内容。

## 功能一览

| 类别 | 功能 |
| --- | --- |
| 代码编辑 | 语法高亮、多光标、括号配对、行注释与块注释、折叠、自动换行、代码缩略图 |
| 文本处理 | 行移动、复制、排序与去重，大小写和命名风格转换，清理行尾空白 |
| 工作区 | 拖放打开、最近打开记录、工作区恢复、文件排除规则 |
| 集成终端 | 选择「查看 → 终端」或按 <kbd>Ctrl</kbd> + <kbd>&#96;</kbd> 切换终端。选择「终端 → 新建终端」或加按 <kbd>Shift</kbd> 新建会话。支持分屏、查找和从文件夹右键打开。 |
| 文件管理 | 新建、复制、移动、重命名、移到回收站、复制路径 |
| 文件预览 | 单击预览、双击保留标签页、Markdown 渲染、图片预览、SVG 源码编辑 |
| 快速打开 | 文件模糊匹配、`:` 行列跳转、`@` 文件符号、`#` 工作区符号、`%` 正文搜索、`>` 命令 |
| 查找替换 | 选区查找、跨文件替换、路径筛选、全字匹配、正则表达式、保留大小写 |
| 状态栏 | 文件大小、行列定位、缩进检测与转换、编码、换行符、语言模式 |
| Git 操作 | 初始化、并排或行内对比、暂存、提交、分支管理、提取、拉取、推送与同步 |
| 仓库与历史 | 多仓库、工作树、子模块、提交时间线、分支图、历史差异 |
| Git 行级更改 | 点击行号旁的标记预览差异。保存文件后可暂存当前更改块，或选中文本并右键选择「暂存所选行」。 |
| 合并冲突 | 在「合并更改」中打开文件，逐处比较或采用当前、传入或双方更改。保存后确认暂存。 |
| 本地历史 | 右键点击文件标签，选择「查看本地历史记录」对比并恢复旧版本。保存时在本机保留每个文件最近 20 个旧版本，单版上限 1 MiB，总计最多 512 个版本、64 MiB。 |
| 搜索与替换预览 | 右键选择「在文件夹中查找…」。搜索面板可回看或清空当前工作区的搜索历史，替换前可逐文件查看差异。 |
| 个性化 | 界面语言、主题、字号、行号、用户与工作区设置 |

## 编辑辅助

- 输入两个字符后，编辑器会从当前文档的光标附近和当前语言的关键字中提供候选。按 `Ctrl+Space` 可手动触发，按 `Tab` 或 `Enter` 接受，按 `Esc` 关闭。
- 在命令面板选择「配置代码片段」，为用户或工作区添加前缀和模板。例如 `pair(${1:key}, ${2:value}, $1)$0` 会同步编辑两个 `$1`。输入前缀或选择「插入代码片段」后，用 `Tab` 和 `Shift+Tab` 在占位符间跳转，最后停在 `$0`。
- 点击面包屑中的目录或文件名切换文件，点击符号定位声明。展开资源管理器底部的「文件大纲」可筛选和跳转。按 `F12` 或在快速打开中输入 `#=名称`，按大小写精确查找工作区同名声明。
- 按住 `Cmd`（Windows、Linux 用 `Ctrl`）点击编辑器中的名称可查找同名符号，点击终端中的 `main.go:42:7` 可打开第 42 行第 7 列。

这些功能可在设置中分别关闭，无需语言服务器。

## 构建与测试

MTE 支持 macOS 13 及以上、Windows 10/11 和 Linux（GTK 4.14 及以上）。三个平台均支持 x64 和 ARM64。[go.mod](go.mod) 已固定 MyGo 命令行工具版本，构建产物位于 `build/`。

```sh
go tool mygo build -skip-dmg -skip-installer  # 构建当前系统和架构的应用
go tool mygo dev                              # 文件变更时自动重载
go test ./...                                 # 运行全部测试
go test -race ./...                           # 检查数据竞争
go tool mygo vet .                            # 检查原生界面代码
```

## 致谢

- [MyGo](https://github.com/egoist/mygo)
- [Visual Studio Code](https://github.com/microsoft/vscode)
- [Material Icon Theme](https://github.com/material-extensions/vscode-material-icon-theme)

## 许可证

MTE 采用 [GNU 通用公共许可证第 3 版](LICENSE)（`GPL-3.0-only`）。
