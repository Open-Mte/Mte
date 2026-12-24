package osutil

import (
	"slices"
	"sync"
)

var (
	loginEnvMu     sync.RWMutex
	loginEnvLoaded bool
	loginEnvVal    []string
)

// LoginEnv resolves and caches the user's login-shell environment so GUI
// desktop bundles (such as macOS .app) can find tools installed via Homebrew,
// Go, Cargo, nvm, pnpm, etc.
func LoginEnv() []string {
	loginEnvMu.RLock()
	if loginEnvLoaded {
		cloned := slices.Clone(loginEnvVal)
		loginEnvMu.RUnlock()
		return cloned
	}
	loginEnvMu.RUnlock()

	computed := computeLoginEnv()
	loginEnvMu.Lock()
	loginEnvVal = computed
	loginEnvLoaded = true
	cloned := slices.Clone(loginEnvVal)
	loginEnvMu.Unlock()
	return cloned
}

// ResetLoginEnv clears the cached login environment so newly installed tools
// or updated PATH directories are discovered immediately.
func ResetLoginEnv() {
	loginEnvMu.Lock()
	loginEnvLoaded = false
	loginEnvVal = nil
	loginEnvMu.Unlock()
}
