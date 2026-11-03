package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Arnav717/oryn/internal/config"
	"github.com/Arnav717/oryn/internal/detect"
	"github.com/Arnav717/oryn/internal/source"
	"github.com/Arnav717/oryn/internal/store"
)

// projStat summarises one project (or all of them) for the home screen.
type projStat struct {
	Deps, Direct      int
	Vulns, Crit, High int
	MaxSev            int // severity rank of the worst vuln, -1 when clean
	Outdated          int
	Missing           bool // the project directory no longer exists
}

func (m *Model) computeStats() {
	m.stats = map[string]projStat{}
	by := map[string][]detect.Dep{}
	for _, d := range m.snap.Deps {
		by[d.Project] = append(by[d.Project], d)
	}
	for _, p := range m.cfg.Projects {
		st := m.statsFor(by[p])
		_, err := os.Stat(p)
		st.Missing = err != nil
		m.stats[p] = st
	}
	m.total = m.statsFor(m.snap.Deps)
}

func (m *Model) statsFor(deps []detect.Dep) projStat {
	st := projStat{MaxSev: -1, Deps: len(deps)}
	seen := map[string]bool{}
	outdated := map[string]bool{}
	for _, d := range deps {
		if d.Direct {
			st.Direct++
		}
		if k := source.DepKey(d); !seen[k] {
			seen[k] = true
			for _, v := range m.snap.Vulns[k] {
				st.Vulns++
				switch v.Severity {
				case "CRITICAL":
					st.Crit++
				case "HIGH":
					st.High++
				}
				st.MaxSev = max(st.MaxSev, source.SeverityRank(v.Severity))
			}
		}
		pk := source.PkgKey(d.Ecosystem, d.Name)
		if d.Direct && source.Outdated(d.Version, m.snap.Latest[pk]) {
			outdated[pk] = true
		}
	}
	st.Outdated = len(outdated)
	return st
}

type itemKind int

const (
	itemProject itemKind = iota
	itemAddCwd
	itemAddPath
)

type homeItem struct {
	kind itemKind
	path string
}

// homeItems is the rows of the Projects tab.
func (m *Model) homeItems() []homeItem {
	var items []homeItem
	for _, p := range m.cfg.Projects {
		items = append(items, homeItem{kind: itemProject, path: p})
	}
	if home, _ := os.UserHomeDir(); m.cwd != "" && m.cwd != home && m.watchedRoot(m.cwd) == "" {
		items = append(items, homeItem{kind: itemAddCwd, path: m.cwd})
	}
	return append(items, homeItem{kind: itemAddPath})
}

// watchedRoot returns the watched project containing dir, preferring the
// deepest match, or "".
func (m *Model) watchedRoot(dir string) string {
	best := ""
	for _, p := range m.cfg.Projects {
		if (dir == p || strings.HasPrefix(dir, p+string(filepath.Separator))) && len(p) > len(best) {
			best = p
		}
	}
	return best
}

// cwdItem is the menu row to preselect: the project you launched oryn in.
func (m *Model) cwdItem() int {
	if root := m.watchedRoot(m.cwd); root != "" {
		for i, it := range m.homeItems() {
			if it.kind == itemProject && it.path == root {
				return i
			}
		}
	}
	return 0
}

func (m *Model) clampHome() {
	m.homeCursor = max(0, min(m.homeCursor, len(m.homeItems())-1))
}

// openScope opens one project, or with "" the all-projects Health tab.
func (m *Model) openScope(scope string) {
	m.screen = screenProject
	if scope == "" {
		m.screen = screenHealth
	}
	m.scope = scope
	m.focus = pPackages
	m.cursor = [numPanes]int{}
	m.offset = [numPanes]int{}
	m.detail = ""
	m.tab, m.rsub, m.pwin, m.pwCur = tabOverview, svOverview, pwNeeds, [numPWins]int{}
	m.rcur, m.roff = [numSubs]int{}, [numSubs]int{}
	if m.snap != nil {
		m.index()
		m.clampAll()
	}
}

func (m Model) handleProjectsKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.adding {
		return m.handleAddKey(k)
	}

	items := m.homeItems()
	m.clampHome()

	if m.confirmRm {
		m.confirmRm = false
		if k.String() == "y" && items[m.homeCursor].kind == itemProject {
			return m.removeProject(items[m.homeCursor].path)
		}
		return m, nil
	}

	switch k.String() {
	case "q":
		return m, tea.Quit
	case "esc":
		m.openSection(secHome)
	case "?":
		m.showHelp = true
	case "r":
		return m, m.startRefresh()
	case "j", "down":
		m.homeCursor = min(m.homeCursor+1, len(items)-1)
	case "k", "up":
		m.homeCursor = max(m.homeCursor-1, 0)
	case "g", "home":
		m.homeCursor = 0
	case "G", "end":
		m.homeCursor = len(items) - 1
	case "enter", "l", "right":
		return m.activate(items[m.homeCursor])
	case "A":
		return m.openAccounts("")
	case "D":
		m.openSection(secDeploys)
	case "c":
		m.openSection(secActivity)
	case "a":
		return m.startAdd(m.cwd)
	case "f":
		return m.openFinder()
	case "d", "x":
		if items[m.homeCursor].kind == itemProject {
			m.confirmRm = true
		}
	}
	return m, nil
}

func (m Model) activate(it homeItem) (tea.Model, tea.Cmd) {
	switch it.kind {
	case itemProject:
		m.openScope(it.path)
	case itemAddCwd:
		return m.addProject(it.path)
	case itemAddPath:
		return m.startAdd(m.cwd)
	}
	return m, nil
}

func (m Model) startAdd(prefill string) (tea.Model, tea.Cmd) {
	if m.cfg.Ephemeral {
		m.flash = "projects were set with -p and can't be edited here"
		return m, nil
	}
	m.adding = true
	// End on a separator so the box opens listing the folders inside.
	m.setAddPath(strings.TrimSuffix(config.ShortHome(prefill), string(filepath.Separator)) + string(filepath.Separator))
	return m, m.pathInput.Focus()
}

// setAddPath replaces what is typed in the add box and relists.
func (m *Model) setAddPath(v string) {
	m.pathInput.SetValue(v)
	m.pathInput.CursorEnd()
	m.addList, m.addSel = listDirs(v, m.cfg.Projects), -1
}

// handleAddKey edits the add-project path: tab completes like a shell, the
// arrows pick from the folders listed, shift+tab goes up a folder.
func (m Model) handleAddKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	l := m.addList
	switch k.String() {
	case "esc":
		m.adding = false
		m.pathInput.Blur()
		return m, nil
	case "enter":
		path := m.pathInput.Value()
		if m.addSel >= 0 && m.addSel < len(l.Entries) {
			path = l.Base + l.Entries[m.addSel].Name
		}
		m.adding = false
		m.pathInput.Blur()
		return m.addProject(path)
	case "tab":
		if m.addSel >= 0 && m.addSel < len(l.Entries) {
			m.setAddPath(l.Base + l.Entries[m.addSel].Name + "/")
			return m, nil
		}
		if c := completePath(m.pathInput.Value(), l); c != m.pathInput.Value() {
			m.setAddPath(c)
		} else if len(l.Entries) > 1 {
			m.addSel = 0 // nothing more to fill in: start picking instead
		}
		return m, nil
	case "shift+tab":
		m.setAddPath(parentPath(m.pathInput.Value()))
		return m, nil
	case "down", "ctrl+n":
		m.addSel = min(m.addSel+1, len(l.Entries)-1)
		return m, nil
	case "up", "ctrl+p":
		m.addSel = max(m.addSel-1, -1)
		return m, nil
	}
	before := m.pathInput.Value()
	var cmd tea.Cmd
	m.pathInput, cmd = m.pathInput.Update(k)
	if v := m.pathInput.Value(); v != before {
		m.addList, m.addSel = listDirs(v, m.cfg.Projects), -1
	}
	return m, cmd
}

// addLines is the Projects body while adding: the folders that match what
// is typed, like ls, with git repos and watched projects marked.
func (m Model) addLines() []string {
	l := m.addList
	where := config.ShortHome(l.Dir)
	if abs, err := filepath.Abs(l.Dir); err == nil {
		where = config.ShortHome(abs)
	}
	head := "  Folders in " + sBold.Render(where)
	if l.Prefix != "" {
		head += sDim.Render("  starting with ") + sAccent.Render(l.Prefix)
	}
	lines := []string{"", head, ""}
	switch {
	case l.Err != nil:
		lines = append(lines, sBad.Render("  can't list this folder: ")+sDim.Render(l.Err.Error()))
	case len(l.Entries) == 0:
		lines = append(lines, sDim.Render("  no folders match"))
	default:
		vis := max(3, m.h-m.chrome()-2-6)
		off := max(0, m.addSel-vis+1)
		end := min(len(l.Entries), off+vis)
		if off > 0 {
			lines = append(lines, sDim.Render(fmt.Sprintf("    … %d above", off)))
		}
		for i := off; i < end; i++ {
			e := l.Entries[i]
			marker, name := "  ", e.Name+"/"
			if i == m.addSel {
				marker, name = sAccent.Render("▸ "), sBold.Render(name)
			}
			tag := ""
			switch {
			case e.Watched:
				tag = sDim.Render("watching")
			case e.Git:
				tag = sAccent.Render("git")
			}
			lines = append(lines, "  "+marker+pad(name, 32)+tag)
		}
		if end < len(l.Entries) {
			lines = append(lines, sDim.Render(fmt.Sprintf("    … %d more, keep typing to narrow", len(l.Entries)-end)))
		}
	}
	return append(lines, "", sDim.Render("  tab complete · ↑↓ pick · shift+tab up a folder · enter add · esc cancel"))
}

func (m Model) addProject(raw string) (tea.Model, tea.Cmd) {
	if m.cfg.Ephemeral {
		m.flash = "projects were set with -p and can't be edited here"
		return m, nil
	}
	abs, err := filepath.Abs(config.ExpandHome(strings.TrimSpace(raw)))
	if err != nil {
		m.flash = err.Error()
		return m, nil
	}
	if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
		m.flash = config.ShortHome(abs) + " is not a directory"
		return m, nil
	}
	if slices.Contains(m.cfg.Projects, abs) {
		m.flash = "already watching " + config.ShortHome(abs)
		return m, nil
	}
	m.cfg.Projects = append(m.cfg.Projects, abs)
	m.flash = "watching " + config.ShortHome(abs)
	if err := m.cfg.Save(); err != nil {
		m.flash = "added, but could not save config: " + err.Error()
	}
	m.homeCursor = slices.Index(m.cfg.Projects, abs)
	return m, m.startRefresh()
}

func (m Model) removeProject(path string) (tea.Model, tea.Cmd) {
	if m.cfg.Ephemeral {
		m.flash = "projects were set with -p and can't be edited here"
		return m, nil
	}
	i := slices.Index(m.cfg.Projects, path)
	if i < 0 {
		return m, nil
	}
	m.cfg.Projects = slices.Delete(m.cfg.Projects, i, i+1)
	m.flash = "stopped watching " + config.ShortHome(path)
	if err := m.cfg.Save(); err != nil {
		m.flash = "removed, but could not save config: " + err.Error()
	}
	if m.snap != nil { // drop its deps now instead of waiting for the refresh
		m.snap.Deps = slices.DeleteFunc(slices.Clone(m.snap.Deps), func(d detect.Dep) bool { return d.Project == path })
		m.index()
		m.clampAll()
	}
	m.clampHome()
	return m, m.startRefresh()
}

// projectLines renders the Projects tab.
func (m Model) projectLines() []string {
	if m.adding {
		return m.addLines()
	}
	cw := m.w - 2
	items := m.homeItems()
	n := len(m.cfg.Projects)

	const nameW, ghW, deployW = 20, 18, 24
	pathW := max(8, cw-2-nameW-ghW-deployW)

	lines := []string{""}
	if n == 0 {
		lines = append(lines, sDim.Render("  Nothing watched yet. Pick a directory below to start."), "")
	} else {
		lines = append(lines, sDim.Render("  "+pad("PROJECT", nameW)+pad("FOLDER", pathW)+pad("GITHUB", ghW)+"DEPLOY"))
	}

	addGap := true
	for i, it := range items {
		marker := "  "
		if i == m.homeCursor {
			marker = sAccent.Render("▸ ")
		}

		if it.kind != itemProject {
			if addGap && n > 0 {
				lines = append(lines, "")
			}
			addGap = false
			label, hint := "Add a project…", sDim.Render("a")
			if it.kind == itemAddCwd {
				label, hint = "Add current directory", sDim.Render(config.ShortHome(it.path))
			}
			lines = append(lines, marker+sAccent.Render("+ ")+pad(label, nameW+2)+hint)
			continue
		}

		name, st := filepath.Base(it.path), m.stats[it.path]
		if i == m.homeCursor {
			name = sBold.Render(name)
		}
		if st.Missing {
			lines = append(lines, marker+pad(name, nameW)+sBad.Render("directory missing"))
			continue
		}
		lines = append(lines, marker+pad(name, nameW-1)+" "+pad(sDim.Render(config.ShortHome(it.path)), pathW)+
			pad(m.repoCell(it.path), ghW)+m.deployCell(it.path))
	}
	return lines
}

// upstreamPart is the one-phrase upstream summary.
func (m Model) upstreamPart() string {
	down := 0
	for _, s := range m.snap.Status {
		if !s.OK() {
			down++
		}
	}
	if down > 0 {
		return sBad.Render(fmt.Sprintf("%d upstream issue(s)", down))
	}
	return sOK.Render("upstream ok")
}

// sinceEvents lists events newer than the previous visit, most severe
// first. Repo baselines are bookkeeping, not news.
func (m Model) sinceEvents() []store.Event {
	if m.snap == nil || m.since.IsZero() {
		return nil
	}
	if m.sinceLoaded {
		return m.sinceDB
	}
	var out []store.Event
	seen := map[string]bool{}
	for _, e := range append(append([]store.Event(nil), m.snap.New...), m.snap.Events...) {
		if e.Kind == "repo" || seen[e.Key] || (!e.At.After(m.since) && !isNewKey(m.snap.New, e.Key)) {
			continue
		}
		seen[e.Key] = true
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Severity > out[j].Severity })
	return out
}

func isNewKey(evs []store.Event, key string) bool {
	return slices.ContainsFunc(evs, func(e store.Event) bool { return e.Key == key })
}

// sinceRow is one display line of the since section: a single event, or
// several vulns in the same package folded together.
type sinceRow struct {
	sev  int
	line string
	url  string
	evs  []store.Event // every event folded into this row
}

// groupSince folds vuln events for the same package@version into one row so a
// single bad package doesn't crowd out everything else. Order follows evs.
func groupSince(evs []store.Event) []sinceRow {
	var rows []sinceRow
	idx := map[string]int{}   // package@version -> index into rows
	count := map[string]int{} // package@version -> vulns folded
	first := map[string]store.Event{}
	for _, e := range evs {
		pkg := vulnPkg(e)
		if pkg == "" {
			rows = append(rows, sinceRow{e.Severity, eventLine(e), e.URL, []store.Event{e}})
			continue
		}
		count[pkg]++
		if count[pkg] == 1 {
			first[pkg] = e
			idx[pkg] = len(rows)
			rows = append(rows, sinceRow{e.Severity, eventLine(e), e.URL, []store.Event{e}})
			continue
		}
		rows[idx[pkg]].evs = append(rows[idx[pkg]].evs, e)
		f := first[pkg]
		rows[idx[pkg]].line = sDim.Render(f.At.Format("Jan02 15:04")) + " " + rankStyle(f.Severity).Render(pad("VULN", 7)) + " " +
			fmt.Sprintf("%d vulns in %s, worst %s", count[pkg], pkg, strings.ToLower(sevName(f.Severity)))
	}
	return rows
}

// vulnPkg extracts "package@version" from a vuln event key
// ("vuln:<id>:<ecosystem>:<package>@<version>"), or "" for other events.
func vulnPkg(e store.Event) string {
	if e.Kind != "vuln" {
		return ""
	}
	parts := strings.SplitN(e.Key, ":", 4)
	if len(parts) < 4 {
		return ""
	}
	return parts[3]
}

func sevName(rank int) string {
	return []string{"unknown", "low", "medium", "high", "critical"}[min(max(rank, 0), 4)]
}

func shortAgo(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "moments"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// loadSince reads everything newer than the previous visit from the store,
// since the snapshot only holds the latest 200 events.
func (m *Model) loadSince() {
	m.sinceLoaded = false
	if m.st == nil || m.since.IsZero() {
		return
	}
	evs, err := m.st.Since(m.since)
	if err != nil {
		return
	}
	m.sinceDB, m.sinceLoaded = evs, true
}
