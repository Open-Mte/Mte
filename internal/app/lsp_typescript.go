package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

const (
	tsServerProgram  = "typescript-language-server"
	tsNativeProgram  = "tsc"
	vueServerProgram = "vue-language-server"
	vueTSPluginName  = "@vue/typescript-plugin"
)

// tsModuleFolders matches typescript-language-server's lookup order for project
// TypeScript installations, including Yarn PnP and pnpm SDK adapters.
var tsModuleFolders = []string{
	"node_modules/typescript/lib",
	".vscode/pnpify/typescript/lib",
	".yarn/sdks/typescript/lib",
	".pnpm/sdks/typescript/lib",
}

// tsProjectLib walks upward from dir and returns the nearest TypeScript lib
// directory found in the project, matching typescript-language-server.
func tsProjectLib(dir string) string {
	if dir == "" {
		return ""
	}
	cur := filepath.Clean(dir)
	for {
		for _, rel := range tsModuleFolders {
			cand := filepath.Join(cur, filepath.FromSlash(rel))
			if info, err := os.Stat(cand); err == nil && info.IsDir() {
				return cand
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

// tsProjectHasTSServer reports whether the nearest project TypeScript
// installation provides lib/tsserver.js (TypeScript 5/6).
func tsProjectHasTSServer(root string) bool {
	lib := tsProjectLib(root)
	if lib == "" {
		return false
	}
	return isRegularFile(filepath.Join(lib, "tsserver.js"))
}

// tsServerUsable checks via filesystem inspection only (without spawning any
// process) whether typescript-language-server can locate lib/tsserver.js for
// root. TypeScript 7 removes tsserver.js in favor of `tsc --lsp --stdio`.
func tsServerUsable(root, serverPath string) bool {
	if tsProjectHasTSServer(root) {
		return true
	}
	pkgDir := tsServerPackageDir(serverPath)
	if pkgDir == "" {
		// Unrecognized installation layout (e.g. wrapper script or custom test
		// stub): assume usable rather than blocking startup.
		return true
	}
	cur := pkgDir
	for {
		tsDir := filepath.Join(cur, "node_modules", "typescript")
		if info, err := os.Stat(tsDir); err == nil && info.IsDir() {
			return isRegularFile(filepath.Join(tsDir, "lib", "tsserver.js"))
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return false
}

func tsServerPackageDir(serverPath string) string {
	var candidates []string
	if realPath, err := filepath.EvalSymlinks(serverPath); err == nil {
		cur := filepath.Dir(realPath)
		for {
			if filepath.Base(cur) == tsServerProgram {
				candidates = append(candidates, cur)
				break
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	binDir := filepath.Dir(serverPath)
	candidates = append(candidates,
		filepath.Join(binDir, "node_modules", tsServerProgram),
		filepath.Join(filepath.Dir(binDir), "lib", "node_modules", tsServerProgram),
	)
	if filepath.Base(binDir) == ".bin" && filepath.Base(filepath.Dir(binDir)) == "node_modules" {
		candidates = append(candidates, filepath.Join(filepath.Dir(binDir), tsServerProgram))
	}
	for _, dir := range candidates {
		if isRegularFile(filepath.Join(dir, "package.json")) {
			return dir
		}
	}
	return ""
}

func tsPackageDirForTSC(tscPath string) string {
	var candidates []string
	if realPath, err := filepath.EvalSymlinks(tscPath); err == nil {
		binDir := filepath.Dir(realPath)
		if filepath.Base(binDir) == "bin" {
			candidates = append(candidates, filepath.Dir(binDir))
		}
	}
	dir := filepath.Dir(tscPath)
	candidates = append(candidates,
		filepath.Join(dir, "node_modules", "typescript"),
		filepath.Join(filepath.Dir(dir), "lib", "node_modules", "typescript"),
	)
	if filepath.Base(dir) == ".bin" && filepath.Base(filepath.Dir(dir)) == "node_modules" {
		candidates = append(candidates, filepath.Join(filepath.Dir(dir), "typescript"))
	}
	for _, pkg := range candidates {
		if filepath.Base(pkg) == "typescript" && isRegularFile(filepath.Join(pkg, "package.json")) {
			return pkg
		}
	}
	return ""
}

// isNativeTypeScript7 reports whether tsc belongs to a TypeScript 7 package
// (identified by the absence of lib/tsserver.js, since TS 5/6 tsc does not
// accept --lsp --stdio).
func isNativeTypeScript7(tscPath string) bool {
	pkg := tsPackageDirForTSC(tscPath)
	if pkg == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(pkg, "lib", "tsserver.js"))
	return os.IsNotExist(err)
}

// findNativeTypeScript7 locates a TypeScript 7 `tsc` executable, checking the
// project's node_modules/.bin/tsc beside its TypeScript package first and then
// falling back to PATH.
func findNativeTypeScript7(projectRoot, workspaceRoot string, env []string) (string, bool, bool) {
	if lib := tsProjectLib(projectRoot); lib != "" {
		suffix := filepath.FromSlash("node_modules/typescript/lib")
		if strings.HasSuffix(filepath.Clean(lib), suffix) {
			binDir := filepath.Join(filepath.Dir(filepath.Dir(lib)), ".bin")
			if prog, ok := findExecutableInDir(binDir, tsNativeProgram); ok && isNativeTypeScript7(prog) {
				return prog, true, true
			}
		}
	}
	if prog, ok := findExecutableInPath(tsNativeProgram, env); ok && isNativeTypeScript7(prog) {
		return prog, false, true
	}
	return "", false, false
}

// vueTypeScriptInitOptions returns initializationOptions that attach
// @vue/typescript-plugin to typescript-language-server when root depends on
// Vue and @vue/language-server is installed, along with whether the plugin
// package was resolved from inside the project/workspace directory.
func vueTypeScriptInitOptions(root, workspaceRoot string, env []string) (map[string]any, bool) {
	if !projectDependsOnVue(root) {
		return nil, false
	}
	vueProg, vueFromProject, ok := findExecutableWithOrigin(vueServerProgram, root, workspaceRoot, []string{"node_modules/.bin/vue-language-server"}, env)
	if !ok {
		return nil, false
	}
	pkgDir := vueLanguageServerPackageDir(vueProg)
	if pkgDir == "" {
		return nil, false
	}
	fromProj := vueFromProject || isInsideProjectRoots(pkgDir, root, workspaceRoot)
	return map[string]any{
		"plugins": []map[string]any{
			{
				"name":      vueTSPluginName,
				"location":  pkgDir,
				"languages": []string{"vue"},
			},
		},
	}, fromProj
}

func vueLanguageServerPackageDir(vueServerPath string) string {
	var candidates []string
	if realPath, err := filepath.EvalSymlinks(vueServerPath); err == nil {
		cur := filepath.Dir(realPath)
		for {
			if filepath.Base(cur) == "language-server" && filepath.Base(filepath.Dir(cur)) == "@vue" {
				candidates = append(candidates, cur)
				break
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	nested := filepath.FromSlash("node_modules/@vue/language-server")
	binDir := filepath.Dir(vueServerPath)
	candidates = append(candidates,
		filepath.Join(binDir, nested),
		filepath.Join(filepath.Dir(binDir), "lib", nested),
	)
	if filepath.Base(binDir) == ".bin" && filepath.Base(filepath.Dir(binDir)) == "node_modules" {
		candidates = append(candidates, filepath.Join(filepath.Dir(binDir), "@vue", "language-server"))
	}
	for _, dir := range candidates {
		if isRegularFile(filepath.Join(dir, "package.json")) {
			return dir
		}
	}
	return ""
}

func projectDependsOnVue(root string) bool {
	if root == "" {
		return false
	}
	manifestPath := filepath.Join(root, "package.json")
	info, err := os.Stat(manifestPath)
	if err != nil || info.IsDir() || info.Size() > 1<<20 {
		return false
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return false
	}
	var manifest struct {
		Dependencies     map[string]any `json:"dependencies"`
		DevDependencies  map[string]any `json:"devDependencies"`
		PeerDependencies map[string]any `json:"peerDependencies"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return false
	}
	_, d1 := manifest.Dependencies["vue"]
	_, d2 := manifest.DevDependencies["vue"]
	_, d3 := manifest.PeerDependencies["vue"]
	return d1 || d2 || d3
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
