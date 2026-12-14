package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// Stamp is the per-run snapshot record: which commit was read, which registry
// bytes came out, which commit the registry belongs to, and which evidence
// granted the verdicts.
//
// It lives in its own small file, never inside the registry: the registry's rows
// must stay one per data point, and a timestamp inside them would rewrite every
// row on every run and bury the real diff.
type Stamp struct {
	GitSHA string `json:"git_sha"`

	// RegistrySHA256 proves *that* the contract is the one a tape was produced
	// under. It does not say how to get it back.
	RegistrySHA256 string `json:"registry_sha256"`

	// RegistryCommit says how to get it back: resolving a revision should be one
	// `git show <registry_commit>:<registry path>`, not a search through history
	// for a blob. gen writes the commit the registry was generated against, so
	// the answer is exact whenever the registry is committed unchanged by that
	// run — which is the normal case, since gen is idempotent.
	RegistryCommit string `json:"registry_commit"`

	ExpositionSHA256 string `json:"exposition_sha256"`
	GeneratedAt      string `json:"generated_at"`
}

// NewStamp records one run. The timestamp is UTC and second-resolution: two runs
// a millisecond apart are the same run for the purpose of resolving a tape.
func NewStamp(gitSHA, registryCommit string, registryBytes, expositionBytes []byte, at time.Time) Stamp {
	return Stamp{
		GitSHA:           gitSHA,
		RegistrySHA256:   SHA256(registryBytes),
		RegistryCommit:   registryCommit,
		ExpositionSHA256: SHA256(expositionBytes),
		GeneratedAt:      at.UTC().Format(time.RFC3339),
	}
}

// SHA256 is the hex digest of b, the form every _sha256 field is written in.
func SHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// EvidenceRunID names the bytes an evidence adapter read, as `sha256:<hex>`. It
// is a digest rather than a clock so a run is reproducible: two gen passes over
// the same exposition write the same verdict identity.
func EvidenceRunID(artefact []byte) string {
	return "sha256:" + SHA256(artefact)
}

// WriteStamp writes the stamp next to the registry, replacing the previous one.
func WriteStamp(path string, s Stamp) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("registry: encode stamp: %w", err)
	}
	data = append(data, '\n')
	if err := saveFile(path, data); err != nil {
		return fmt.Errorf("registry: write stamp: %w", err)
	}
	return nil
}

// StampPath is where the stamp for a registry file lives: registry.json becomes
// registry.stamp.json, in the same directory.
func StampPath(registryPath string) string {
	ext := filepath.Ext(registryPath)
	return strings.TrimSuffix(registryPath, ext) + ".stamp.json"
}
