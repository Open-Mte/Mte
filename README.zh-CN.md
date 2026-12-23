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

![MTE 深色主题下的编辑界面，左侧为资源管理器，中间是带语法高亮的 markup.go，右侧为代码缩略图](website/assets/screenshots/mte-zh-CN.png)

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
- 同一文件分栏编辑时，各栏共享内容和撤销历史，独立保留选区与滚动位置。
- 搜索包含未保存的修改，批量替换可逐文件撤销。
- 保存前检查文件是否被外部修改，避免覆盖新内容。

## 功能一览

| 类别 | 功能 |
| --- | --- |
| 代码编辑 | 语法高亮、多光标、括号配对、行注释与块注释、折叠、自动换行、代码缩略图 |
| 编辑辅助 | 单词与关键字补全、代码片段、占位符联动编辑 |
| 文本处理 | 行移动、复制、排序与去重，大小写和命名风格转换，清理行尾空白 |
| 快速打开 | 文件模糊匹配、`:` 行列跳转、`@` 文件符号、`#` 工作区符号、`%` 正文搜索、`>` 命令 |
| 代码导航 | 面包屑、文件大纲、同名声明查找、前进与后退 |
| 查找替换 | 选区与文件夹搜索、搜索历史、路径筛选、全字匹配、正则表达式、保留大小写、跨文件替换与差异预览 |
| 工作区 | 拖放打开、最近访问、文件排除规则、恢复分栏布局、标签页和草稿 |
| 文件管理 | 新建、复制、移动、重命名、移到回收站、复制路径、另存为、自动保存 |
| 文件预览 | 单击预览、双击保留标签页、Markdown 渲染、图片预览、SVG 源码编辑 |
| 本地历史 | 文件时间线、版本对比与还原、从保存记录中找回已删除的文件 |
| 集成终端 | 多会话、分屏、输出查找、从文件夹启动、点击路径跳转到文件行列 |
| 状态栏 | 文件大小、行列定位、缩进检测与转换、编码、换行符、语言模式 |
| Git 操作 | 初始化、暂存、提交、分支管理、提取、拉取、推送与同步 |
| Git 差异 | 行内与并排对比、行级变更标记、按行或按块暂存、取消暂存与还原 |
| 合并冲突 | 三方对比、逐处解决冲突、编辑并暂存合并结果 |
| 仓库与历史 | 多仓库、工作树、子模块、提交时间线、分支图、历史差异 |
| 个性化 | 界面语言、主题、字号、行号、按键绑定、用户与工作区设置 |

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
