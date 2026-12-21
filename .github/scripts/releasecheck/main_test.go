package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type releaseFixture struct {
	dir, configPath string
	key             ed25519.PrivateKey
	config          config
	manifests       map[string]manifest
}

func newReleaseFixture(t *testing.T) *releaseFixture {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	f := &releaseFixture{
		dir:        dir,
		configPath: filepath.Join(dir, "mygo.json"),
		key:        key,
		manifests:  make(map[string]manifest),
	}
	f.config.Slug = "mte"
	f.config.Identifier = "com.example.mte"
	f.config.Updates.GitHub = "Open-Mte/mte"
	f.config.Updates.PublicKey = base64.StdEncoding.EncodeToString(pub)
	for _, target := range []string{"darwin-arm64", "darwin-amd64", "windows-amd64", "linux-amd64"} {
		archive := "mte-1.2.3-" + target + ".tar.gz"
		file := f.writeSigned(t, archive, "archive", target, "1.2.3", "", []byte("archive-"+target))
		f.manifests[target] = manifest{
			Version:    "1.2.3",
			signedFile: file,
		}
	}
	f.save(t)
	return f
}

func (f *releaseFixture) writeSigned(t *testing.T, name, kind, target, version, from string, body []byte) signedFile {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), body, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	stmt := fmt.Appendf(nil, "mygo-update-file-2\napp %s\nkind %s\ntarget %s\nversion %s\nfrom %s\nsha256 %x\n", f.config.Identifier, kind, target, version, from, sum[:])
	return signedFile{
		From:       from,
		URL:        "https://github.com/" + f.config.Updates.GitHub + "/releases/download/v" + version + "/" + name,
		Size:       int64(len(body)),
		Signature:  base64.StdEncoding.EncodeToString(ed25519.Sign(f.key, sum[:])),
		Signature2: base64.StdEncoding.EncodeToString(ed25519.Sign(f.key, stmt)),
	}
}

func (f *releaseFixture) save(t *testing.T) {
	t.Helper()
	cfg, err := json.MarshalIndent(f.config, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.configPath, cfg, 0o644); err != nil {
		t.Fatal(err)
	}
	for target, m := range f.manifests {
		data, err := json.MarshalIndent(m, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.dir, "update-"+target+".json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCheckValidRelease(t *testing.T) {
	f := newReleaseFixture(t)
	m := f.manifests["darwin-arm64"]
	m.Deltas = []signedFile{
		f.writeSigned(t, "mte-1.2.2-to-1.2.3-darwin-arm64.delta", "delta", "darwin-arm64", "1.2.3", "1.2.2", []byte("delta-data")),
	}
	f.manifests["darwin-arm64"] = m
	f.save(t)

	if err := check(f.dir, f.configPath, "1.2.3", strings.Split(defaultPlatforms, ",")); err != nil {
		t.Fatalf("valid release rejected: %v", err)
	}
}

func TestRejectInvalidUpdates(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*testing.T, *releaseFixture, *manifest)
	}{
		{"wrong version", func(_ *testing.T, _ *releaseFixture, m *manifest) { m.Version = "1.2.2" }},
		{"wrong repository", func(_ *testing.T, _ *releaseFixture, m *manifest) {
			m.URL = strings.Replace(m.URL, "Open-Mte/mte", "other/repository", 1)
		}},
		{"wrong platform archive", func(_ *testing.T, f *releaseFixture, m *manifest) {
			m.signedFile = f.manifests["windows-amd64"].signedFile
		}},
		{"wrong size", func(_ *testing.T, _ *releaseFixture, m *manifest) { m.Size++ }},
		{"wrong signature", func(_ *testing.T, _ *releaseFixture, m *manifest) {
			m.Signature = base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
		}},
		{"wrong statement signature", func(_ *testing.T, _ *releaseFixture, m *manifest) {
			m.Signature2 = base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
		}},
		{"changed archive", func(t *testing.T, f *releaseFixture, _ *manifest) {
			path := filepath.Join(f.dir, "mte-1.2.3-darwin-arm64.tar.gz")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			data[0] ^= 1
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"missing delta", func(t *testing.T, f *releaseFixture, m *manifest) {
			delta := f.writeSigned(t, "mte-1.2.2-to-1.2.3-darwin-arm64.delta", "delta", "darwin-arm64", "1.2.3", "1.2.2", []byte("delta"))
			m.Deltas = []signedFile{delta}
			if err := os.Remove(filepath.Join(f.dir, filepath.Base(delta.URL))); err != nil {
				t.Fatal(err)
			}
		}},
		{"delta missing from", func(t *testing.T, f *releaseFixture, m *manifest) {
			delta := f.writeSigned(t, "mte-1.2.2-to-1.2.3-darwin-arm64.delta", "delta", "darwin-arm64", "1.2.3", "1.2.2", []byte("delta"))
			delta.From = ""
			m.Deltas = []signedFile{delta}
		}},
		{"delta outside release", func(t *testing.T, f *releaseFixture, m *manifest) {
			delta := f.writeSigned(t, "test.delta", "delta", "darwin-arm64", "1.2.3", "1.2.2", []byte("delta"))
			delta.URL = "https://other.invalid/test.delta"
			m.Deltas = []signedFile{delta}
		}},
		{"wrong public key", func(t *testing.T, f *releaseFixture, _ *manifest) {
			key, _, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			f.config.Updates.PublicKey = base64.StdEncoding.EncodeToString(key)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newReleaseFixture(t)
			m := f.manifests["darwin-arm64"]
			test.change(t, f, &m)
			f.manifests["darwin-arm64"] = m
			f.save(t)
			if err := check(f.dir, f.configPath, "1.2.3", strings.Split(defaultPlatforms, ",")); err == nil {
				t.Fatal("invalid or incomplete update would have been published")
			}
		})
	}
}

func TestRejectMissingPlatform(t *testing.T) {
	for _, target := range []string{"darwin-arm64", "darwin-amd64", "windows-amd64", "linux-amd64"} {
		t.Run(target, func(t *testing.T) {
			f := newReleaseFixture(t)
			name := "update-" + target + ".json"
			if err := os.Remove(filepath.Join(f.dir, name)); err != nil {
				t.Fatal(err)
			}
			if err := check(f.dir, f.configPath, "1.2.3", strings.Split(defaultPlatforms, ",")); err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("missing platform manifest was not rejected: %v", err)
			}
		})
	}
}

func TestRejectInvalidLinuxUpdates(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*testing.T, *releaseFixture, *manifest)
	}{
		{"wrong platform archive", func(_ *testing.T, f *releaseFixture, m *manifest) {
			m.signedFile = f.manifests["windows-amd64"].signedFile
		}},
		{"missing archive", func(t *testing.T, f *releaseFixture, m *manifest) {
			if err := os.Remove(filepath.Join(f.dir, filepath.Base(m.URL))); err != nil {
				t.Fatal(err)
			}
		}},
		{"wrong signature", func(_ *testing.T, _ *releaseFixture, m *manifest) {
			m.Signature = base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newReleaseFixture(t)
			m := f.manifests["linux-amd64"]
			test.change(t, f, &m)
			f.manifests["linux-amd64"] = m
			f.save(t)
			if err := check(f.dir, f.configPath, "1.2.3", strings.Split(defaultPlatforms, ",")); err == nil || !strings.Contains(err.Error(), "update-linux-amd64.json") {
				t.Fatalf("invalid Linux update was not rejected: %v", err)
			}
		})
	}
}

func TestRejectMacOSArchitectureMismatch(t *testing.T) {
	for target, other := range map[string]string{"darwin-arm64": "darwin-amd64", "darwin-amd64": "darwin-arm64"} {
		t.Run(target, func(t *testing.T) {
			f := newReleaseFixture(t)
			m := f.manifests[target]
			m.signedFile = f.manifests[other].signedFile
			f.manifests[target] = m
			f.save(t)
			if err := check(f.dir, f.configPath, "1.2.3", strings.Split(defaultPlatforms, ",")); err == nil || !strings.Contains(err.Error(), "update-"+target+".json") {
				t.Fatalf("manifest pointing at the other macOS architecture was not rejected: %v", err)
			}
		})
	}
}

func TestRejectUniversalPlatform(t *testing.T) {
	f := newReleaseFixture(t)
	if err := check(f.dir, f.configPath, "1.2.3", []string{"darwin/universal"}); err == nil || !strings.Contains(err.Error(), "unsupported release platform") {
		t.Fatalf("Universal release platform was not rejected: %v", err)
	}
}
