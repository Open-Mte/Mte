package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBuildReleaseData(t *testing.T) {
	dir := t.TempDir()
	mygoPath := filepath.Join(dir, "mygo.json")
	goModPath := filepath.Join(dir, "go.mod")
	changelogPath := filepath.Join(dir, "CHANGELOG.md")

	if err := os.WriteFile(mygoPath, []byte(`{
  "version": "0.2.0",
  "updates": { "github": "Open-Mte/Mte" }
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(goModPath, []byte(`module mte

go 1.27.3

toolchain go1.27.5

require (
	github.com/egoist/mygo v1.0.0-beta.14
)
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(changelogPath, []byte(`# Changelog

## 0.2.0 - 2026-12-30

### 新增
- 功能 A：第一条更新说明。
- 功能 B：第二条更新说明，
  支持续行拼接。
- 功能 C：第三条更新说明。

### 变更
- 变更 D：第四条更新说明。

### 修复
- 修复 E：第五条更新说明。

## 0.1.1 - 2026-12-22

### 新增
- 旧版本说明。
`), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := buildReleaseData(mygoPath, goModPath, changelogPath, "", 4)
	if err != nil {
		t.Fatalf("buildReleaseData failed: %v", err)
	}
	if got.Version != "0.2.0" {
		t.Fatalf("Version = %q, want 0.2.0", got.Version)
	}
	if got.Date != "2026-12-30" {
		t.Fatalf("Date = %q, want 2026-12-30", got.Date)
	}
	if got.GoVersion != "1.27.3" {
		t.Fatalf("GoVersion = %q, want 1.27.3", got.GoVersion)
	}
	if got.MyGoVersion != "v1.0.0-beta.14" {
		t.Fatalf("MyGoVersion = %q, want v1.0.0-beta.14", got.MyGoVersion)
	}
	if got.TotalItems != 5 {
		t.Fatalf("TotalItems = %d, want 5", got.TotalItems)
	}
	if len(got.Items) != 4 {
		t.Fatalf("len(Items) = %d, want 4", len(got.Items))
	}
	if got.Items[1].Text != "功能 B：第二条更新说明， 支持续行拼接。" {
		t.Fatalf("Items[1].Text = %q", got.Items[1].Text)
	}
	if got.Items[3].Category != "变更" || got.Items[3].Text != "变更 D：第四条更新说明。" {
		t.Fatalf("Items[3] = %+v", got.Items[3])
	}

	gotAll, err := buildReleaseData(mygoPath, goModPath, changelogPath, "", 0)
	if err != nil {
		t.Fatalf("buildReleaseData(all) failed: %v", err)
	}
	if gotAll.TotalItems != 5 || len(gotAll.Items) != 5 {
		t.Fatalf("all items: TotalItems=%d len(Items)=%d, want 5/5", gotAll.TotalItems, len(gotAll.Items))
	}
	if gotAll.Items[4].Category != "修复" || gotAll.Items[4].Text != "修复 E：第五条更新说明。" {
		t.Fatalf("Items[4] = %+v", gotAll.Items[4])
	}
}

func TestExtractLatestChangelogIgnoresFencedHeadings(t *testing.T) {
	md := "# Changelog\n\n## 0.1.1 - 2026-12-22\n\n### 新增\n- 第一条\n\n```md\n## 0.1.1 - 1999-01-01\n- 假条目\n```\n\n- 第二条\n"
	date, items, err := extractLatestChangelog(md, "0.1.1")
	if err != nil {
		t.Fatalf("extractLatestChangelog failed: %v", err)
	}
	if date != "2026-12-22" {
		t.Fatalf("date = %q, want 2026-12-22", date)
	}
	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2 (%+v)", len(items), items)
	}
}
