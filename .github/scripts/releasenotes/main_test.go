package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractSection(t *testing.T) {
	doc := strings.Join([]string{
		"# Changelog",
		"",
		"## 0.2.0 - 2026-12-30",
		"",
		"### 新增",
		"- 新功能 A",
		"",
		"```md",
		"## 0.1.0",
		"code fence heading should not split section",
		"```",
		"",
		"### 修复",
		"- 修复 B",
		"",
		"## [0.1.0] - 2026-12-21",
		"",
		"- 初始发布",
		"",
	}, "\n")

	got, err := extractSection(doc, "0.2.0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(got, "### 新增\n- 新功能 A") || !strings.Contains(got, "### 修复\n- 修复 B") || strings.Contains(got, "初始发布") {
		t.Fatalf("unexpected notes:\n%s", got)
	}

	prev, err := extractSection(doc, "0.1.0")
	if err != nil {
		t.Fatalf("unexpected error for bracketed heading: %v", err)
	}
	if prev != "- 初始发布" {
		t.Fatalf("got %q, want %q", prev, "- 初始发布")
	}
}

func TestReadVersionErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "CHANGELOG.md")
	content := strings.Join([]string{
		"# Changelog",
		"",
		"## 0.2.0 - 2026-12-30",
		"",
		"## 0.1.0 - 2026-12-21",
		"- first",
		"",
		"## 0.1.0 - 2026-12-20",
		"- duplicate",
		"",
	}, "\n")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name    string
		version string
		want    string
	}{
		{"empty version", "", "version is required"},
		{"missing version", "0.3.0", "missing"},
		{"empty section", "0.2.0", "empty"},
		{"duplicate section", "0.1.0", "duplicate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readVersion(path, tc.version)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got error %v, want substring %q", err, tc.want)
			}
		})
	}
}
