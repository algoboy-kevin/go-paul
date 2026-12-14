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

// Stamp is the per-run snapshot record of F1: which commit was read, which
// registry bytes came out, and which exposition granted the emission verdicts.
//
// It lives in its own small file, never inside the registry: the registry's rows
// must stay one per data point, and a timestamp inside them would rewrite every
// row on every run and bury the real diff.
type Stamp struct {
	GitSHA           string `json:"git_sha"`
	RegistrySHA256   string `json:"registry_sha256"`
	ExpositionSHA256 string `json:"exposition_sha256"`
	GeneratedAt      string `json:"generated_at"`
}

// NewStamp records one run. The timestamp is UTC and second-resolution: two runs
// a millisecond apart are the same run for the purpose of resolving a tape.
func NewStamp(gitSHA string, registryBytes, expositionBytes []byte, at time.Time) Stamp {
	return Stamp{
		GitSHA:           gitSHA,
		RegistrySHA256:   SHA256(registryBytes),
		ExpositionSHA256: SHA256(expositionBytes),
		GeneratedAt:      at.UTC().Format(time.RFC3339),
	}
}

// SHA256 is the hex digest of b, the form every _sha256 field is written in.
func SHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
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
