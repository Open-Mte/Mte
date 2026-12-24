# MTE Benchmarks

基于 [MyGo Benchmarks](https://mygo.run/zh/benchmarks) 口径的 MTE 性能基准测试脚本（当前仅支持 macOS），默认输出结构化 JSON 到 `website/assets/benchmarks.json`。

## 运行

默认无焦点运行（不抢焦点；双屏自动放到副屏），临时文件与测试进程在结束或中断后自动清理：

```sh
# 跑全量默认基准（5 轮，50 MiB 大日志，输出到 website/assets/benchmarks.json）
go run ./benchmarks/run

# 复用已有二进制
go run ./benchmarks/run -bin build/dev/darwin-arm64/MTE.app/Contents/MacOS/MTE

# 按需指定场景、轮次或大文件大小
go run ./benchmarks/run -only startup,workspace,timeline -runs 3 -large-mb 50

# 前台独占模式
go run ./benchmarks/run -focus
```

## 测试场景

| 场景 (`-only`) | 输出字段 | 说明 |
| --- | --- | --- |
| `startup` | `scenes.startup` | 空窗口冷启动首帧、稳定帧、空闲内存与 CPU |
| `workspace` | `scenes.workspace` | 打开当前仓库与源码文件的常驻内存、峰值内存与空闲 CPU |
| `timeline` | `memoryTimeline` | 空窗口、项目仓库、大日志文件每 1s 采样 1 次、共 60 次（1s ~ 60s）内存曲线 |
| `open` | `scenes.mediumFileOpen` / `largeFileOpen` | 1 MiB 与默认 50 MiB `.log` 打开耗时及加载阶段拆解 |
| `scroll` | `scenes.largeFileScroll` | 大日志文件 `glide`（480 DIP/s）与 `fling`（8000 DIP/s）滚动 FPS、帧间隔、CPU 与峰值内存 |

## 输出格式（`schemaVersion: 1`）

- 内存与大小单位为 `bytes`（macOS `phys_footprint`），耗时为 `ms`，CPU 为单核百分比（`100% = 1000 ms/s`）。
- 重复测量的指标统一为 `{ "median", "low", "high", "runs" }`。
