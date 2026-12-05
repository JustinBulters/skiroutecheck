package web

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"testing"
)

// The footer history (changelog.json) and CHANGELOG.md are kept by hand;
// they must list the same versions in the same order.
func TestChangelogInSync(t *testing.T) {
	md, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	var fromMD []string
	for _, m := range regexp.MustCompile(`(?m)^## \[([0-9]+\.[0-9]+\.[0-9]+)\]`).FindAllSubmatch(md, -1) {
		fromMD = append(fromMD, string(m[1]))
	}
	var entries []struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(changelogJSON, &entries); err != nil {
		t.Fatal(err)
	}
	var fromJSON []string
	for _, e := range entries {
		fromJSON = append(fromJSON, e.Version)
	}
	if len(fromMD) == 0 || !slices.Equal(fromMD, fromJSON) {
		t.Fatalf("CHANGELOG.md %v != changelog.json %v", fromMD, fromJSON)
	}
}
