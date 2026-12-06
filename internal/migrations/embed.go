// Package migrations embeds the goose SQL migrations applied at boot.
package migrations

import (
	"embed"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// FS holds the versioned SQL migration files. Files are named
// <version>_<description>.sql so goose can order them.
//
//go:embed *.sql
var FS embed.FS

// Versions lists the embedded migration versions in ascending order.
func Versions() ([]int64, error) {
	entries, err := FS.ReadDir(".")
	if err != nil {
		return nil, fmt.Errorf("migrations: read embedded directory: %w", err)
	}
	versions := make([]int64, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}
		prefix, _, ok := strings.Cut(name, "_")
		if !ok {
			return nil, fmt.Errorf("migrations: %q is not named <version>_<description>.sql", name)
		}
		version, err := strconv.ParseInt(prefix, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("migrations: parse version of %q: %w", name, err)
		}
		versions = append(versions, version)
	}
	sort.Slice(versions, func(i, j int) bool { return versions[i] < versions[j] })
	return versions, nil
}
