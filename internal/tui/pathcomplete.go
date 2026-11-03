package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Arnav717/oryn/internal/config"
)

// dirEntry is one folder shown while typing a project path.
type dirEntry struct {
	Name    string
	Git     bool // has a .git of its own
	Watched bool // already a project
}

// dirList is what the add-project box lists for the current input: the
// folders in the typed directory whose names start with the last segment.
type dirList struct {
	Base    string // the input up to and including its last separator, as typed
	Dir     string // Base expanded, the folder being listed
	Prefix  string // the partial name after Base
	Entries []dirEntry
	Err     error
}

// splitPath cuts input after its last separator. "~" alone means the home
// folder, so it lists like "~/".
func splitPath(input string) (base, prefix string) {
	if input == "~" {
		return "~/", ""
	}
	i := strings.LastIndexAny(input, "/"+string(filepath.Separator))
	return input[:i+1], input[i+1:]
}

// listDirs lists the folders matching input. Matching ignores case, and
// hidden folders only show once the partial name starts with a dot.
func listDirs(input string, watched []string) dirList {
	base, prefix := splitPath(input)
	dir := config.ExpandHome(base)
	if dir == "" {
		dir = "."
	}
	l := dirList{Base: base, Dir: dir, Prefix: prefix}
	ents, err := os.ReadDir(dir)
	if err != nil {
		l.Err = err
		return l
	}
	low := strings.ToLower(prefix)
	for _, e := range ents {
		name := e.Name()
		if strings.HasPrefix(name, ".") && !strings.HasPrefix(prefix, ".") {
			continue
		}
		if !strings.HasPrefix(strings.ToLower(name), low) {
			continue
		}
		full := filepath.Join(dir, name)
		if !e.IsDir() {
			if e.Type()&os.ModeSymlink == 0 {
				continue
			}
			if fi, err := os.Stat(full); err != nil || !fi.IsDir() { // follow links to folders
				continue
			}
		}
		_, gerr := os.Stat(filepath.Join(full, ".git"))
		abs, _ := filepath.Abs(full)
		l.Entries = append(l.Entries, dirEntry{Name: name, Git: gerr == nil, Watched: slices.Contains(watched, abs)})
	}
	slices.SortFunc(l.Entries, func(a, b dirEntry) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return l
}

// completePath is what tab turns input into: a single match is filled in
// with a trailing separator so the next tab lists inside it; several
// matches are filled in as far as they agree. Nothing to add returns input.
func completePath(input string, l dirList) string {
	switch len(l.Entries) {
	case 0:
		return input
	case 1:
		return l.Base + l.Entries[0].Name + "/"
	}
	common := l.Entries[0].Name
	for _, e := range l.Entries[1:] {
		n := 0
		for n < len(common) && n < len(e.Name) && common[n] == e.Name[n] {
			n++
		}
		common = common[:n]
	}
	// Only move forward: case-insensitive matches can agree on less than
	// was typed.
	if len(common) <= len(l.Prefix) {
		return input
	}
	return l.Base + common
}

// parentPath is the folder above the one input is listing, ending in a
// separator, for shift+tab.
func parentPath(input string) string {
	base, _ := splitPath(input)
	dir := config.ExpandHome(base)
	if dir == "" {
		dir, _ = os.Getwd()
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return input
	}
	up := filepath.Dir(abs)
	return strings.TrimSuffix(config.ShortHome(up), string(filepath.Separator)) + string(filepath.Separator)
}
