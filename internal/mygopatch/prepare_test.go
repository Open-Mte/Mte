package mygopatch

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func createTestModuleZip(t *testing.T, module, version string, files map[string]string) string {
	t.Helper()
	zipPath := filepath.Join(t.TempDir(), "mod.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	prefix := module + "@" + version + "/"
	for name, content := range files {
		w, err := zw.Create(prefix + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return zipPath
}

func setupTestRepo(t *testing.T, version, sum string, patchRel, patchContent string) (string, string) {
	t.Helper()
	root := t.TempDir()
	goMod := "module testapp\n\ngo 1.27.3\n\nrequire (\n\tgithub.com/egoist/mygo " + version + "\n)\n"
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := "{\n  \"module\": \"github.com/egoist/mygo\",\n  \"version\": \"" + version + "\",\n  \"sum\": \"" + sum + "\",\n  \"patches\": [\"" + patchRel + "\"]\n}\n"
	if err := os.WriteFile(filepath.Join(root, ManifestName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, filepath.FromSlash(patchRel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(patchContent), 0o644); err != nil {
		t.Fatal(err)
	}
	zipPath := createTestModuleZip(t, "github.com/egoist/mygo", version, map[string]string{
		"go.mod":    "module github.com/egoist/mygo\n\ngo 1.27.3\n",
		"hello.txt": "line1\nold\nline3\n",
	})
	return root, zipPath
}

func TestPrepareAppliesPatchesCachesAndDetectsTamper(t *testing.T) {
	const (
		ver = "v1.0.0-beta.16"
		sum = "h1:testsum="
	)
	patch := "diff --git a/hello.txt b/hello.txt\n--- a/hello.txt\n+++ b/hello.txt\n@@ -1,3 +1,3 @@\n line1\n-old\n+new\n line3\n"
	root, zipPath := setupTestRepo(t, ver, sum, "third_party/001-hello.patch", patch)

	downloads := 0
	dl := func(_, _, _ string) (string, string, error) {
		downloads++
		return zipPath, sum, nil
	}

	// 1. Fresh prepare extracts, applies patch, and writes managed go.work.
	res1, err := Prepare(Options{RootDir: root, Download: dl})
	if err != nil {
		t.Fatalf("first Prepare failed: %v", err)
	}
	if res1.Reused || downloads != 1 {
		t.Fatalf("expected fresh build (reused=%v downloads=%d)", res1.Reused, downloads)
	}
	if !strings.Contains(filepath.Base(res1.Dir), "mygo@"+ver+"-") {
		t.Fatalf("prepared dir name %q missing @version prefix", res1.Dir)
	}
	gotText, err := os.ReadFile(filepath.Join(res1.Dir, "hello.txt"))
	if err != nil || string(gotText) != "line1\nnew\nline3\n" {
		t.Fatalf("patched hello.txt = %q (err=%v)", gotText, err)
	}
	goWork, err := os.ReadFile(filepath.Join(root, "go.work"))
	if err != nil || !strings.HasPrefix(string(goWork), goWorkHeader) || !strings.Contains(string(goWork), filepath.Base(res1.Dir)) {
		t.Fatalf("unexpected go.work:\n%s", goWork)
	}

	// 2. Second prepare reuses verified cache without redownloading.
	res2, err := Prepare(Options{RootDir: root, Download: dl})
	if err != nil {
		t.Fatalf("second Prepare failed: %v", err)
	}
	if !res2.Reused || downloads != 1 {
		t.Fatalf("expected cache reuse (reused=%v downloads=%d)", res2.Reused, downloads)
	}

	// 3. Manual edit inside prepared dir fails integrity check until -rebuild.
	if err := os.WriteFile(filepath.Join(res1.Dir, "hello.txt"), []byte("tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Prepare(Options{RootDir: root, Download: dl}); err == nil || !strings.Contains(err.Error(), "-rebuild") {
		t.Fatalf("expected integrity error mentioning -rebuild, got %v", err)
	}

	// 4. Rebuild restores clean patched copy and preserves previous dir as backup.
	res3, err := Prepare(Options{RootDir: root, Rebuild: true, Download: dl})
	if err != nil {
		t.Fatalf("rebuild Prepare failed: %v", err)
	}
	if res3.Reused || downloads != 2 {
		t.Fatalf("expected rebuild (reused=%v downloads=%d)", res3.Reused, downloads)
	}
	gotText, _ = os.ReadFile(filepath.Join(res3.Dir, "hello.txt"))
	if string(gotText) != "line1\nnew\nline3\n" {
		t.Fatalf("rebuilt hello.txt = %q", gotText)
	}
	entries, _ := os.ReadDir(filepath.Join(root, depsRelDir))
	foundBackup := false
	for _, e := range entries {
		if strings.Contains(e.Name(), ".previous-") {
			foundBackup = true
		}
	}
	if !foundBackup {
		t.Fatalf("expected .previous-* backup after -rebuild, entries=%v", entries)
	}
}

func TestPrepareNormalizesPatchLineEndings(t *testing.T) {
	patch := "diff --git a/hello.txt b/hello.txt\r\n--- a/hello.txt\r\n+++ b/hello.txt\r\n@@ -1,3 +1,3 @@\r\n line1\r\n-old\r\n+new\r\n line3\r\n"
	root, zipPath := setupTestRepo(t, "v1.0.0-beta.16", "h1:testsum=", "third_party/001-hello.patch", patch)
	dl := func(_, _, _ string) (string, string, error) { return zipPath, "h1:testsum=", nil }

	res, err := Prepare(Options{RootDir: root, Download: dl})
	if err != nil {
		t.Fatalf("Prepare failed for CRLF patch: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(res.Dir, "hello.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "line1\nnew\nline3\n" {
		t.Fatalf("patched hello.txt = %q", got)
	}
}

func TestPrepareRefusesCustomGoWorkAndVersionMismatch(t *testing.T) {
	const (
		ver = "v1.0.0-beta.16"
		sum = "h1:testsum="
	)
	patch := "diff --git a/hello.txt b/hello.txt\n--- a/hello.txt\n+++ b/hello.txt\n@@ -1,3 +1,3 @@\n line1\n-old\n+new\n line3\n"
	root, zipPath := setupTestRepo(t, ver, sum, "third_party/001-hello.patch", patch)
	dl := func(_, _, _ string) (string, string, error) { return zipPath, sum, nil }

	// Unmanaged custom go.work must never be overwritten.
	if err := os.WriteFile(filepath.Join(root, "go.work"), []byte("go 1.27.3\n\nuse .\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Prepare(Options{RootDir: root, Download: dl}); err == nil || !strings.Contains(err.Error(), "unmanaged custom go.work") {
		t.Fatalf("expected unmanaged go.work error, got %v", err)
	}
	_ = os.Remove(filepath.Join(root, "go.work"))

	// Sum mismatch must fail.
	badDL := func(_, _, _ string) (string, string, error) { return zipPath, "h1:wrong=", nil }
	if _, err := Prepare(Options{RootDir: root, Download: badDL}); err == nil || !strings.Contains(err.Error(), "sum mismatch") {
		t.Fatalf("expected sum mismatch error, got %v", err)
	}
}
