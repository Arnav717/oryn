package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pathTree makes root/{alpha,alpine,beta/.git,.hidden} and a file.
func pathTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{"alpha", "alpine", "beta/.git", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "alps.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func names(l dirList) string {
	var out []string
	for _, e := range l.Entries {
		out = append(out, e.Name)
	}
	return strings.Join(out, ",")
}

func TestListDirs(t *testing.T) {
	root := pathTree(t)
	l := listDirs(root+"/", []string{filepath.Join(root, "alpha")})
	if names(l) != "alpha,alpine,beta" {
		t.Fatalf("listing = %s (files and hidden folders should be left out)", names(l))
	}
	if !l.Entries[0].Watched || l.Entries[1].Watched || !l.Entries[2].Git || l.Entries[1].Git {
		t.Errorf("marks = %+v", l.Entries)
	}
	if got := names(listDirs(root+"/AL", nil)); got != "alpha,alpine" {
		t.Errorf("prefix match ignoring case = %s", got)
	}
	if got := names(listDirs(root+"/.", nil)); got != ".hidden" {
		t.Errorf("dot prefix = %s, want hidden folders", got)
	}
	if l := listDirs(root+"/nope/", nil); l.Err == nil {
		t.Error("listing a missing folder should report an error")
	}
}

func TestCompletePath(t *testing.T) {
	root := pathTree(t)
	for in, want := range map[string]string{
		root + "/b":     root + "/beta/",  // one match: filled in and entered
		root + "/a":     root + "/alp",    // several: as far as they agree
		root + "/alp":   root + "/alp",    // nothing more to add
		root + "/z":     root + "/z",      // no match
		root + "/alpha": root + "/alpha/", // exact name: step inside
	} {
		if got := completePath(in, listDirs(in, nil)); got != want {
			t.Errorf("complete(%q) = %q, want %q", in, got, want)
		}
	}
	if got := parentPath(root + "/beta/"); got != root+"/" {
		t.Errorf("parentPath = %q", got)
	}
	if got := parentPath("/"); got != "/" {
		t.Errorf("parentPath(/) = %q", got)
	}
}

func TestAddBoxKeys(t *testing.T) {
	root := pathTree(t)
	m := shellModel()
	m.cfg.Path = filepath.Join(t.TempDir(), "config.toml")
	m.screen = screenProjects
	next, _ := m.startAdd(root)
	m = next.(Model)
	if m.pathInput.Value() != root+"/" || names(m.addList) != "alpha,alpine,beta" {
		t.Fatalf("opened on %q listing %s", m.pathInput.Value(), names(m.addList))
	}
	body := strings.Join(m.projectLines(), "\n")
	for _, want := range []string{"alpha/", "beta/", "git", "tab complete"} {
		if !strings.Contains(body, want) {
			t.Errorf("listing is missing %q:\n%s", want, body)
		}
	}

	m = press(t, m, "a", "tab")
	if m.pathInput.Value() != root+"/alp" {
		t.Fatalf("tab = %q", m.pathInput.Value())
	}
	m = press(t, m, "tab") // stuck between alpha and alpine: start picking
	if m.addSel != 0 {
		t.Fatalf("second tab should highlight the first match, sel = %d", m.addSel)
	}
	m = press(t, m, "down", "tab") // alpine, and step inside
	if m.pathInput.Value() != root+"/alpine/" || m.addSel != -1 {
		t.Fatalf("picked tab = %q sel %d", m.pathInput.Value(), m.addSel)
	}
	m = press(t, m, "shift+tab")
	if m.pathInput.Value() != root+"/" {
		t.Fatalf("shift+tab = %q", m.pathInput.Value())
	}
	m = press(t, m, "down", "down", "down", "enter") // beta
	if m.adding || len(m.cfg.Projects) != 3 || m.cfg.Projects[2] != filepath.Join(root, "beta") {
		t.Fatalf("enter on a highlighted folder added %v", m.cfg.Projects)
	}
}
