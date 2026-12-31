<p align="center">
  <img src="packaging/icon.png" alt="MTE" width="128" height="128">
</p>

<h1 align="center">MTE</h1>

<p align="center"><a href="README.md">English</a> · <strong>简体中文</strong></p>

<p align="center">一款轻量、响应迅速的原生代码编辑器，支持 macOS、Windows 和 Linux。</p>

<p align="center">
  <a href="https://github.com/Open-Mte/Mte/releases/latest"><img src="https://img.shields.io/github/v/release/Open-Mte/Mte?label=MTE&color=4F6EF7" alt="MTE 最新版本"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27.3%2B-00ADD8" alt="Go 1.27.3 或更高版本"></a>
  <a href="https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.16"><img src="https://img.shields.io/badge/MyGo-v1.0.0--beta.16-6E40C9" alt="MyGo v1.0.0-beta.16"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-GPLv3-blue" alt="GNU GPL v3.0"></a>
</p>

![MTE 深色主题下的编辑界面，左侧为资源管理器，中间是带语法高亮的 markup.go，右侧为代码缩略图](website/assets/screenshots/mte-zh-CN.png)

## 快速开始

安装 [Go 1.27.3 或更高版本](https://go.dev/dl/)；项目模块会选择 Go 1.27.5 作为工具链。先运行补丁：

```sh
go run ./cmd/prepare-mygo
```

之后在项目根目录任选一条命令启动 MTE 开发调试。

```sh
go run . .            # 打开当前目录
go run . ./main.go    # 打开文件，以所在目录作为工作区
go run .              # 恢复上次的工作区
```

## 特点

- 用 Go 和 [MyGo](https://github.com/egoist/mygo) 构建轻量原生界面，无需 Node.js 或 WebView。
- 目录按需加载，路径索引和工作区搜索在后台运行。
- 同一文件分栏编辑时，各栏共享内容和撤销历史，独立保留选区与滚动位置。
- 搜索包含未保存的修改，批量替换可逐文件撤销。
- 保存前检查文件是否被外部修改，避免覆盖新内容。

## 功能一览

| 类别 | 功能 |
| --- | --- |
| 代码编辑 | 大文件编辑与增量语法高亮、多光标、括号配对、行/块注释、代码折叠、自动换行、代码缩略图；单词与关键字补全、代码片段（占位符联动）；行移动/复制/排序/去重、大小写与命名风格转换、清理行尾空白；外部工具与 LSP 统一代码/选区格式化及保存时自动格式化与修复 |
| 语言服务 | 本机多语言 LSP 自动检测与同语言多服务器切换（含 TypeScript/Vue 桥接），支持补全、悬停提示、签名帮助、语义高亮、内嵌提示、符号读写高亮、定义/类型定义与引用跳转、内联 Peek、重命名与代码操作；诊断悬停卡片、「问题」面板与多通道「输出」面板 |
| 导航与搜索 | 快速打开（文件模糊匹配、`:` 行列、`@` 文件符号、`#` 工作区符号、`%` 正文、`>` 命令）、面包屑、文件大纲（排序与筛选）、同名声明查找、前进/后退与跳转到上次编辑位置；文件/选区/文件夹查找替换、搜索历史、路径筛选、全字匹配、正则、保留大小写、跨文件替换差异预览与逐文件撤销 |
| 工作区与文件 | 拖放打开、最近访问、文件监听、排除规则、工作区信任、多窗口与会话恢复（标签页、草稿与布局）；资源管理器多选批量操作、文件对比、切换文件自动定位、未命名草稿、新建/复制/移动/重命名/回收站、复制路径、另存为、自动保存与外部修改检测；文件时间线（本地历史版本对比、还原、找回已删文件） |
| 工作台与预览 | 分栏编辑、视图拖拽停靠、辅助侧边栏与水平/垂直布局切换；固定标签页、恢复已关闭标签页、单击预览与双击保留、Markdown 渲染、图片预览、SVG 源码编辑；状态栏（文件大小、行列、缩进检测与转换、编码、换行符与语言模式） |
| Git 版本控制 | 仓库初始化、暂存、提交、分支、提取/拉取/推送/同步与自动提取，支持多仓库、工作树、子模块、更改列表排序与视图切换及内置凭据/SSH 认证；行内与并排差异（支持折叠未更改区域与图片预览）、行级变更标记、按行或按块暂存/还原、三方合并冲突解决；行尾与状态栏 Blame、提交时间线、分支图、提交详情卡片与历史差异 |
| 集成终端 | 多会话、分屏与拖拽调宽、Shell 配置文件与默认终端、从任意目录启动、运行一次性命令并查看退出码、输出查找、点击路径跳转到文件行列 |
| 命令行与系统集成 | 跨平台 `mte` 命令行与 PATH 安装，支持打开文件/目录、行列定位、双文件差异对比、新开或复用窗口、等待关闭与标准输入；系统右键菜单集成与文件打开方式关联 |
| 偏好与更新 | 界面语言、内置与自定义颜色主题、字号、行号、按键绑定、自定义语言扩展、二级目录设置页（用户与工作区两级配置）以及应用内自动更新 |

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
