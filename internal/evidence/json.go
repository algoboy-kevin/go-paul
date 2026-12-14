package evidence

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// readJSON reads one dump and decodes it strictly.
//
// Strict is the point: an unknown key is a typo or a dump from a tool paul does
// not read, and dropping it silently would verify the half paul understood while
// the operator believed the whole file was checked. The error names the file, the
// JSON path of the offending value and the documented shape to compare against,
// because a dump is repaired by a person with a shell, not by paul guessing.
func readJSON(path, schema string, out any) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w (pass the path of the dump an operator saved; paul never connects to a store)", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return nil, fmt.Errorf("%s: %w (the dump is not the shape this adapter reads; see %s)", path, err, schema)
	}
	return data, nil
}

// dumpStore resolves which store one dump came from: the store the operator named
// on the command line, or the adapter's default when they named the adapter
// instead. The dump's own `store` field is a convenience for the second case and
// is deliberately not a second opinion about the first: one shape covers sibling
// stores (`s3` and `parquet` are one manifest), so the operator naming the store —
// which rows this dump is evidence for — is the only rule that cannot contradict
// itself.
func dumpStore(path, named, declared, fallback string, served []string) (string, error) {
	store := named
	if store == "" {
		store = declared
	}
	if store == "" {
		store = fallback
	}
	for _, candidate := range served {
		if candidate == store {
			return store, nil
		}
	}
	return "", fmt.Errorf("%s: store %q is not one this adapter reads: it reads %s, so pass --evidence <store>=%s for one of them",
		path, store, strings.Join(served, ", "), path)
}
