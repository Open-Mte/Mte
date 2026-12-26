# MyGo Local Patches

MTE maintains lightweight local patches for `github.com/egoist/mygo` without modifying `go.mod`, `go.sum`, or the global Go module cache.

## Workflow

1. All active patches and their apply order are declared in [`mygo-patches.json`](../mygo-patches.json).
2. Run `go run ./cmd/prepare-mygo` after checkout, switching branches, or updating patches.
   - Extracts the verified upstream zip into `.mygo/deps/mygo@<version>-<fingerprint>` (preserving `@<version>` so MyGo reuses prebuilt native libraries).
   - Applies patches in order with `git apply`.
   - Generates a gitignored `go.work` pointing to `.` and the prepared MyGo copy.
3. Run `go run ./cmd/prepare-mygo -rebuild` if you need to recreate a modified cache copy (previous directory is preserved as `.previous-<timestamp>`).
4. Do not edit files under `.mygo/deps/` directly for persistent changes; update the corresponding `.patch` file under `third_party/` and rerun `go run ./cmd/prepare-mygo`.

## Active Patches

- `mygo-001-lineends-uniform.patch`: Avoid allocating a second `rope.Text` (`lineEnds.codes`) for files with uniform line endings (`\n`, `\r\n`, or `\r`), materializing the code rope lazily only when mixed line endings occur.
- `mygo-002-find-stream.patch`: Avoid materializing a full `text.String()` copy and caching an additional full-file `f.lower` copy during `Cmd+F` searches on large buffers (`>= 1 MiB`), using chunked streaming scans instead.
- `mygo-003-metal-ondemand-prefetch.patch`: Defer `CAMetalLayer` next-drawable prefetching (`r.pre.start`) until frames arrive continuously (`< 100ms` interval), avoiding extra 38+ MiB `IOSurface` allocations on idle/empty startup and 2 FPS caret blink while keeping full triple-buffered throughput during scrolling and animation.
- `mygo-004-caret-blink-duration.patch`: Shorten caret idle blink duration (`blinkFor`) from `30s` to `5s` in `ui`, `ui/editor`, and `ui/richtext` so focused editors settle to a steady caret after 5 seconds and allow Metal's idle trim (`trimAfter = 2s`) to release ~60–75 MB of GPU graphics/drawable memory promptly instead of pinning it for 32 seconds after every keystroke or click.
