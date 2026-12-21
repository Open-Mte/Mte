// Extract and validate a version's release notes from CHANGELOG.md.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	file := flag.String("file", "CHANGELOG.md", "path to the Markdown changelog")
	version := flag.String("version", "", "release version without the v prefix")
	output := flag.String("o", "", "Markdown output file; stdout when empty")
	flag.Parse()

	notes, err := readVersion(*file, *version)
	if err == nil && *output != "" {
		if err = os.MkdirAll(filepath.Dir(*output), 0o755); err == nil {
			err = os.WriteFile(*output, []byte(notes), 0o644)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "releasenotes:", err)
		os.Exit(1)
	}
	if *output == "" {
		fmt.Print(notes)
	}
}

func readVersion(path, version string) (string, error) {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	if version == "" {
		return "", errors.New("a release version is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	notes, err := extractSection(string(data), version)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return notes + "\n", nil
}

// extractSection matches MyGo's internal/update/changelog.go parsing rules:
// a version section starts at "## <version>" or "## [<version>]" (optional
// leading "v" and trailing date/text) and ends at the next "## " heading
// outside fenced code blocks.
func extractSection(changelog, version string) (string, error) {
	changelog = strings.ReplaceAll(changelog, "\r\n", "\n")
	var (
		section string
		start   int
		pos     int
		found   int
		notes   string
		fence   byte
		width   int
	)
	save := func(end int) {
		if section != version {
			return
		}
		found++
		if found == 1 {
			notes = strings.TrimSpace(changelog[start:end])
		}
	}
	for line := range strings.Lines(changelog) {
		mark, count, tail := changelogFence(line)
		switch {
		case width > 0:
			if mark == fence && count >= width && strings.TrimSpace(tail) == "" {
				width = 0
			}
		case count >= 3 && (mark != '`' || !strings.Contains(tail, "`")):
			fence, width = mark, count
		case strings.HasPrefix(line, "## "):
			save(pos)
			section = ""
			if fields := strings.Fields(line[3:]); len(fields) != 0 {
				section = strings.TrimPrefix(headingVersion(fields[0]), "v")
			}
			start = pos + len(line)
		}
		pos += len(line)
	}
	save(pos)
	switch {
	case found == 0:
		return "", fmt.Errorf("missing \"## %s\" section", version)
	case found > 1:
		return "", fmt.Errorf("duplicate \"## %s\" section", version)
	case notes == "":
		return "", fmt.Errorf("\"## %s\" section is empty", version)
	}
	return notes, nil
}

func changelogFence(line string) (mark byte, width int, tail string) {
	rest := strings.TrimLeft(line, " ")
	if len(line)-len(rest) > 3 || len(rest) == 0 || (rest[0] != '`' && rest[0] != '~') {
		return 0, 0, ""
	}
	mark = rest[0]
	for width < len(rest) && rest[width] == mark {
		width++
	}
	return mark, width, rest[width:]
}

func headingVersion(s string) string {
	if rest, ok := strings.CutPrefix(s, "["); ok {
		s, _, _ = strings.Cut(rest, "]")
	}
	return s
}
