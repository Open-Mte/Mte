// Generate website/src/data/release.json from mygo.json, go.mod, and CHANGELOG.md.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type mygoConfig struct {
	Version string `json:"version"`
	Updates struct {
		GitHub string `json:"github"`
	} `json:"updates"`
}

type changelogItem struct {
	Category string `json:"category,omitempty"`
	Text     string `json:"text"`
}

type releaseData struct {
	Version      string          `json:"version"`
	Date         string          `json:"date"`
	GoVersion    string          `json:"goVersion"`
	MyGoVersion  string          `json:"mygoVersion"`
	Repo         string          `json:"repo"`
	ChangelogURL string          `json:"changelogUrl"`
	ReleaseURL   string          `json:"releaseUrl"`
	TotalItems   int             `json:"totalItems"`
	Items        []changelogItem `json:"items"`
}

var datePattern = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}\b`)

func main() {
	changelogPath := flag.String("changelog", "CHANGELOG.md", "path to CHANGELOG.md")
	mygoPath := flag.String("mygo", "mygo.json", "path to mygo.json")
	goModPath := flag.String("gomod", "go.mod", "path to go.mod")
	versionFlag := flag.String("version", "", "override release version without v prefix")
	maxItems := flag.Int("max-items", 0, "maximum changelog items to include (0 for all)")
	output := flag.String("o", "website/src/data/release.json", "JSON output path; use - for stdout")
	flag.Parse()

	data, err := buildReleaseData(*mygoPath, *goModPath, *changelogPath, *versionFlag, *maxItems)
	if err != nil {
		fmt.Fprintln(os.Stderr, "websiterelease:", err)
		os.Exit(1)
	}

	encoded, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "websiterelease:", err)
		os.Exit(1)
	}
	encoded = append(encoded, '\n')

	if *output == "-" || *output == "" {
		fmt.Print(string(encoded))
		return
	}
	if err := os.MkdirAll(filepath.Dir(*output), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "websiterelease:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*output, encoded, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "websiterelease:", err)
		os.Exit(1)
	}
}

func buildReleaseData(mygoPath, goModPath, changelogPath, versionOverride string, maxItems int) (releaseData, error) {
	rawMygo, err := os.ReadFile(mygoPath)
	if err != nil {
		return releaseData{}, err
	}
	var cfg mygoConfig
	if err := json.Unmarshal(rawMygo, &cfg); err != nil {
		return releaseData{}, fmt.Errorf("%s: %w", mygoPath, err)
	}

	version := strings.TrimPrefix(strings.TrimSpace(versionOverride), "v")
	if version == "" {
		version = strings.TrimPrefix(strings.TrimSpace(cfg.Version), "v")
	}
	if version == "" {
		return releaseData{}, fmt.Errorf("%s: missing version", mygoPath)
	}

	repo := strings.TrimSpace(cfg.Updates.GitHub)
	if repo == "" {
		repo = "Open-Mte/Mte"
	}

	rawGoMod, err := os.ReadFile(goModPath)
	if err != nil {
		return releaseData{}, err
	}
	goVer, mygoVer, err := parseGoMod(string(rawGoMod))
	if err != nil {
		return releaseData{}, fmt.Errorf("%s: %w", goModPath, err)
	}

	rawChangelog, err := os.ReadFile(changelogPath)
	if err != nil {
		return releaseData{}, err
	}
	date, allItems, err := extractLatestChangelog(string(rawChangelog), version)
	if err != nil {
		return releaseData{}, fmt.Errorf("%s: %w", changelogPath, err)
	}

	items := allItems
	if maxItems > 0 && len(items) > maxItems {
		items = allItems[:maxItems]
	}

	return releaseData{
		Version:      version,
		Date:         date,
		GoVersion:    goVer,
		MyGoVersion:  mygoVer,
		Repo:         repo,
		ChangelogURL: fmt.Sprintf("https://github.com/%s/blob/main/CHANGELOG.md", repo),
		ReleaseURL:   fmt.Sprintf("https://github.com/%s/releases/tag/v%s", repo, version),
		TotalItems:   len(allItems),
		Items:        items,
	}, nil
}

func parseGoMod(src string) (goVer, mygoVer string, err error) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	for line := range strings.Lines(src) {
		trimmed := strings.TrimSpace(line)
		if idx := strings.Index(trimmed, "//"); idx >= 0 {
			trimmed = strings.TrimSpace(trimmed[:idx])
		}
		fields := strings.Fields(trimmed)
		if len(fields) == 2 && fields[0] == "go" && goVer == "" {
			goVer = fields[1]
		}
		if len(fields) == 2 && fields[0] == "github.com/egoist/mygo" && mygoVer == "" {
			mygoVer = fields[1]
		}
		if len(fields) == 3 && fields[0] == "require" && fields[1] == "github.com/egoist/mygo" && mygoVer == "" {
			mygoVer = fields[2]
		}
	}
	if goVer == "" {
		return "", "", errors.New("missing go version directive")
	}
	if mygoVer == "" {
		return "", "", errors.New("missing github.com/egoist/mygo requirement")
	}
	return goVer, mygoVer, nil
}

func extractLatestChangelog(changelog, version string) (string, []changelogItem, error) {
	changelog = strings.ReplaceAll(changelog, "\r\n", "\n")
	var (
		section     string
		sectionDate string
		start       int
		pos         int
		found       int
		body        string
		date        string
		fence       byte
		width       int
	)
	save := func(end int) {
		if section != version {
			return
		}
		found++
		if found == 1 {
			body = strings.TrimSpace(changelog[start:end])
			date = sectionDate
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
			sectionDate = ""
			rest := strings.TrimSpace(line[3:])
			if fields := strings.Fields(rest); len(fields) != 0 {
				section = strings.TrimPrefix(headingVersion(fields[0]), "v")
				sectionDate = datePattern.FindString(rest)
			}
			start = pos + len(line)
		}
		pos += len(line)
	}
	save(pos)

	switch {
	case found == 0:
		return "", nil, fmt.Errorf("missing \"## %s\" section", version)
	case found > 1:
		return "", nil, fmt.Errorf("duplicate \"## %s\" section", version)
	case body == "":
		return "", nil, fmt.Errorf("\"## %s\" section is empty", version)
	}

	items := parseBullets(body)
	if len(items) == 0 {
		return "", nil, fmt.Errorf("\"## %s\" section has no bullet items", version)
	}
	return date, items, nil
}

func parseBullets(body string) []changelogItem {
	var (
		items    []changelogItem
		category string
		fence    byte
		width    int
	)
	for line := range strings.Lines(body) {
		mark, count, tail := changelogFence(line)
		switch {
		case width > 0:
			if mark == fence && count >= width && strings.TrimSpace(tail) == "" {
				width = 0
			}
			continue
		case count >= 3 && (mark != '`' || !strings.Contains(tail, "`")):
			fence, width = mark, count
			continue
		}

		trimmedRight := strings.TrimRight(line, " \t\n")
		if strings.HasPrefix(trimmedRight, "### ") {
			category = strings.TrimSpace(trimmedRight[4:])
			continue
		}
		if rest, ok := cutBullet(trimmedRight); ok {
			if rest != "" {
				items = append(items, changelogItem{
					Category: category,
					Text:     rest,
				})
			}
			continue
		}
		if len(items) > 0 && (strings.HasPrefix(trimmedRight, "  ") || strings.HasPrefix(trimmedRight, "\t")) {
			cont := strings.TrimSpace(trimmedRight)
			if cont != "" {
				items[len(items)-1].Text += " " + cont
			}
		}
	}
	return items
}

func cutBullet(line string) (string, bool) {
	if rest, ok := strings.CutPrefix(line, "- "); ok {
		return strings.TrimSpace(rest), true
	}
	if rest, ok := strings.CutPrefix(line, "* "); ok {
		return strings.TrimSpace(rest), true
	}
	return "", false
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
