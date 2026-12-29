package worker

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func validateWorkerConfig(cfg Config) error {
	if strings.TrimSpace(cfg.PythonBin) == "" {
		return fmt.Errorf("python_bin is required")
	}
	scriptPath := filepath.Clean(strings.TrimSpace(cfg.ScriptPath))
	if !filepath.IsAbs(scriptPath) {
		return fmt.Errorf("script_path must be absolute")
	}
	info, err := os.Lstat(scriptPath)
	if err != nil {
		return fmt.Errorf("stat script_path: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("script_path must not be a symlink")
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("script_path must be a regular file")
	}
	if info.Mode().Perm()&0o002 != 0 {
		return fmt.Errorf("script_path must not be world-writable")
	}
	if err := validateScriptOwner(info); err != nil {
		return err
	}
	if len(cfg.AllowedScriptRoots) > 0 {
		if !pathWithinAnyRoot(scriptPath, cfg.AllowedScriptRoots) {
			return fmt.Errorf("script_path is outside allowed roots")
		}
	}
	return nil
}

func validateScriptOwner(info os.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	ownerUID := stat.Uid
	currentUID := uint32(os.Getuid())
	if ownerUID != 0 && ownerUID != currentUID {
		return fmt.Errorf("script_path owner must be root or current user")
	}
	return nil
}

func pathWithinAnyRoot(path string, roots []string) bool {
	cleanPath := filepath.Clean(path)
	for _, root := range roots {
		cleanRoot := filepath.Clean(strings.TrimSpace(root))
		if cleanRoot == "" || !filepath.IsAbs(cleanRoot) {
			continue
		}
		rel, err := filepath.Rel(cleanRoot, cleanPath)
		if err != nil {
			continue
		}
		if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
			return true
		}
	}
	return false
}
