package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testSHA = "0123456789abcdef0123456789abcdef01234567"

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// TestGitSHAReadsThePlumbing covers the shapes a checkout can take. None of these
// needs git installed, which is the point: the stamp must work on a build machine
// that has the source and nothing else.
func TestGitSHAReadsThePlumbing(t *testing.T) {
	t.Run("loose ref", func(t *testing.T) {
		root := t.TempDir()
		write(t, filepath.Join(root, ".git", "HEAD"), "ref: refs/heads/main\n")
		write(t, filepath.Join(root, ".git", "refs", "heads", "main"), testSHA+"\n")
		assertSHA(t, root)
	})

	t.Run("packed ref", func(t *testing.T) {
		root := t.TempDir()
		write(t, filepath.Join(root, ".git", "HEAD"), "ref: refs/heads/main\n")
		write(t, filepath.Join(root, ".git", "packed-refs"), "# pack-refs with: peeled fully-peeled sorted\n"+testSHA+" refs/heads/main\n")
		assertSHA(t, root)
	})

	t.Run("detached head", func(t *testing.T) {
		root := t.TempDir()
		write(t, filepath.Join(root, ".git", "HEAD"), testSHA+"\n")
		assertSHA(t, root)
	})

	t.Run("worktree sharing the main checkout's refs", func(t *testing.T) {
		main := t.TempDir()
		worktreeGitDir := filepath.Join(main, ".git", "worktrees", "wt")
		write(t, filepath.Join(worktreeGitDir, "HEAD"), "ref: refs/heads/pd/PD-1\n")
		write(t, filepath.Join(worktreeGitDir, "commondir"), "../..\n")
		write(t, filepath.Join(main, ".git", "refs", "heads", "pd", "PD-1"), testSHA+"\n")

		worktree := t.TempDir()
		write(t, filepath.Join(worktree, ".git"), "gitdir: "+worktreeGitDir+"\n")
		assertSHA(t, worktree)
	})
}

func TestGitSHANamesAMissingRepository(t *testing.T) {
	_, err := GitSHA(t.TempDir())
	if err == nil {
		t.Fatal("GitSHA() error = nil, want a refusal outside a repository")
	}
	if !strings.Contains(err.Error(), "--git-sha") {
		t.Fatalf("GitSHA() error = %v, want it to name the way out", err)
	}
}

func TestGitSHANamesAnUnresolvableRef(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".git", "HEAD"), "ref: refs/heads/missing\n")
	if _, err := GitSHA(root); err == nil {
		t.Fatal("GitSHA() error = nil, want a refusal for a ref that is neither loose nor packed")
	}
}

func assertSHA(t *testing.T, root string) {
	t.Helper()
	got, err := GitSHA(root)
	if err != nil {
		t.Fatalf("GitSHA() error = %v, want nil", err)
	}
	if got != testSHA {
		t.Fatalf("GitSHA() = %q, want %q", got, testSHA)
	}
}
