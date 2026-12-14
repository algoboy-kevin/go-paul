package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// GitSHA returns the commit HEAD points at in the repository containing root.
//
// It reads git's plumbing directly — HEAD, the loose ref, packed-refs, and a
// worktree's commondir — instead of running git: paul is a static binary with no
// runtime dependencies, and a stamp that needs git installed is a stamp that goes
// missing on the build machine that needed it. A caller outside a repository can
// pass --git-sha instead.
func GitSHA(root string) (string, error) {
	gitDir, err := gitDirOf(root)
	if err != nil {
		return "", err
	}

	raw, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return "", fmt.Errorf("registry: read %s: %w", filepath.Join(gitDir, "HEAD"), err)
	}
	head := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(head, "ref:") {
		if isSHA(head) {
			return head, nil // detached HEAD
		}
		return "", fmt.Errorf("registry: %s/HEAD is neither a ref nor a commit sha: %q", gitDir, head)
	}
	ref := strings.TrimSpace(strings.TrimPrefix(head, "ref:"))

	// A worktree's git dir holds HEAD but shares its refs with the main checkout.
	dirs := []string{gitDir}
	if raw, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		common := strings.TrimSpace(string(raw))
		if !filepath.IsAbs(common) {
			common = filepath.Join(gitDir, common)
		}
		dirs = append(dirs, common)
	}

	for _, dir := range dirs {
		if raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(ref))); err == nil {
			if sha := strings.TrimSpace(string(raw)); isSHA(sha) {
				return sha, nil
			}
		}
		if sha, ok := packedRef(dir, ref); ok {
			return sha, nil
		}
	}
	return "", fmt.Errorf("registry: %s is not in %s: the ref is neither loose nor in packed-refs (pass --git-sha to stamp a tree that is not a checkout)", ref, gitDir)
}

// gitDirOf finds the git directory of the checkout rooted at root. A .git that is
// a file names it (a worktree or a submodule).
func gitDirOf(root string) (string, error) {
	path := filepath.Join(root, ".git")
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("registry: no .git in %s: run gen inside the repository, or pass --git-sha: %w", root, err)
	}
	if info.IsDir() {
		return path, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("registry: read %s: %w", path, err)
	}
	const prefix = "gitdir:"
	line := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(line, prefix) {
		return "", fmt.Errorf("registry: %s is neither a directory nor a gitdir pointer: %q", path, line)
	}
	dir := strings.TrimSpace(strings.TrimPrefix(line, prefix))
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	return dir, nil
}

// packedRef looks ref up in dir/packed-refs.
func packedRef(dir, ref string) (string, bool) {
	raw, err := os.ReadFile(filepath.Join(dir, "packed-refs"))
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "^") {
			continue
		}
		sha, name, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		if strings.TrimSpace(name) == ref && isSHA(sha) {
			return sha, true
		}
	}
	return "", false
}

// isSHA reports whether s is a hexadecimal object name.
func isSHA(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'a' && r <= 'f':
		case r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}
