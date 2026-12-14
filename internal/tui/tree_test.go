package tui

import (
	"fmt"
	"sort"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// treeOf builds a model holding exactly one row per given compose file, which is
// all the grouping cares about: it comes from the paths, never from the rows.
func treeOf(t *testing.T, paths ...string) Model {
	t.Helper()
	m := newTestModel()
	for i, p := range paths {
		m = feed(t, m, updateEvent(p, fmt.Sprintf("img%02d", i), "1.0", "2.0", "major"))
	}
	return m
}

// nodeIdx is the index of the group with the given key. Tests address groups by
// key because the index is an implementation detail that shifts whenever a path
// sorts in above it.
func nodeIdx(t *testing.T, m Model, key string) int {
	t.Helper()
	for i, n := range m.nodes {
		if n.key == key {
			return i
		}
	}
	t.Fatalf("no group %q; have %v", key, nodeKeys(m))
	return -1
}

func nodeKeys(m Model) []string {
	out := make([]string, 0, len(m.nodes))
	for _, n := range m.nodes {
		out = append(out, n.key)
	}
	return out
}

// The list is flat: every compose file is one group, labelled with its whole
// path, however the files nest on disk.
func TestGroupsAreOnePerFileWhateverTheDirectories(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		paths []string
		want  []string
	}{
		{"a single file with no directory at all", []string{"compose.yml"}, []string{"compose.yml"}},
		{"a deep path stays one group", []string{"a/b/c/compose.yml"}, []string{"a/b/c/compose.yml"}},
		{
			"two files in one directory get no header for the directory",
			[]string{"a/one.yml", "a/two.yml"},
			[]string{"a/one.yml", "a/two.yml"},
		},
		{
			"siblings and cousins are all peers",
			[]string{"srv/apps/db/compose.yml", "srv/apps/web/compose.yml", "srv/other/compose.yml"},
			[]string{"srv/apps/db/compose.yml", "srv/apps/web/compose.yml", "srv/other/compose.yml"},
		},
		{
			// A path scanned on Windows arrives with backslashes; the header is the
			// one place that would otherwise show them, so the key normalises.
			"windows separators are normalised to forward slashes",
			[]string{`tests\folder1\compose.yaml`, `tests\folder2\compose.yaml`},
			[]string{"tests/folder1/compose.yaml", "tests/folder2/compose.yaml"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := treeOf(t, tt.paths...)
			assert.Equal(t, tt.want, nodeKeys(m))
			for _, n := range m.nodes {
				assert.Equal(t, n.key, n.label, "a group is labelled with its whole path")
			}
		})
	}
}

// Rows stream in from many goroutines in whatever order registries answer, so
// the groups may not depend on arrival order — addRow sorts the rows, and the
// groups have to be a pure function of the resulting set.
func TestGroupsAreDeterministicRegardlessOfArrivalOrder(t *testing.T) {
	t.Parallel()

	paths := []string{
		"srv/apps/web/compose.yml",
		"srv/other/compose.yml",
		"srv/apps/db/compose.yml",
		"a/compose.yml",
	}
	want := treeOf(t, paths...).nodes

	orders := [][]string{
		{paths[3], paths[2], paths[1], paths[0]},
		{paths[1], paths[3], paths[0], paths[2]},
		{paths[2], paths[0], paths[3], paths[1]},
	}
	for i, order := range orders {
		assert.Equal(t, want, treeOf(t, order...).nodes, "order %d", i)
	}
}

// The groups are the shape of what is on screen, so they are rebuilt against the
// filtered rows: a file with nothing left to show loses its header. Total still
// counts the hidden rows, so nothing is concealed — see groupInfo.
func TestGroupsFollowTheFilter(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m,
		updateEvent("stacks/blue/compose.yml", "caddy", "2.7", "2.8", "minor"),
		updateEvent("stacks/green/compose.yml", "redis", "7.0", "7.2", "minor"),
		updateEvent("stacks/red/compose.yml", "postgres", "15", "16", "major"),
	)
	all := []string{"stacks/blue/compose.yml", "stacks/green/compose.yml", "stacks/red/compose.yml"}
	require.Equal(t, all, nodeKeys(m))

	m = feed(t, m, keyMsg("2")) // filter=major: only stacks/red has a row left
	assert.Equal(t, []string{"stacks/red/compose.yml"}, nodeKeys(m))
	assert.Equal(t, []string{"stacks/red/compose.yml", "stacks/red/compose.yml/postgres"},
		entryPaths(m))

	// Widening the filter puts the groups back exactly as they were.
	m = feed(t, m, keyMsg("1"))
	require.Equal(t, FilterAll, m.filter)
	assert.Equal(t, all, nodeKeys(m))
}

// threeFiles is the fixture the folding and navigation tests share:
//
//	solo/compose.yml          nginx
//	stacks/blue/compose.yml   caddy, postgres
//	stacks/green/compose.yml  redis
func threeFiles(t *testing.T) Model {
	t.Helper()
	m := newTestModel()
	return feed(t, m,
		updateEvent("stacks/blue/compose.yml", "caddy", "2.7", "2.8", "minor"),
		updateEvent("stacks/blue/compose.yml", "postgres", "15", "16", "major"),
		updateEvent("stacks/green/compose.yml", "redis", "7.0", "7.2", "minor"),
		updateEvent("solo/compose.yml", "nginx", "1.24", "1.25", "major"),
		// On the first header, and past the point where arriving rows still
		// place the cursor: these tests put it where they need it.
		homeKey(),
	)
}

func threeFilesEntries() []string {
	return []string{
		"solo/compose.yml", "solo/compose.yml/nginx",
		"stacks/blue/compose.yml", "stacks/blue/compose.yml/caddy", "stacks/blue/compose.yml/postgres",
		"stacks/green/compose.yml", "stacks/green/compose.yml/redis",
	}
}

func TestEntriesAreHeadersAndRowsInReadingOrder(t *testing.T) {
	t.Parallel()

	m := threeFiles(t)
	require.Equal(t, threeFilesEntries(), entryPaths(m))

	// A header carries its node; a row carries -1 and identifies its file through
	// the path it shares with the header above it.
	for i, e := range m.entries {
		if e.kind == entryHeader {
			require.GreaterOrEqual(t, e.node, 0, "entry %d", i)
			assert.Equal(t, m.nodes[e.node].key, e.path, "a header's path is its node key")
			assert.Equal(t, -1, e.row)
			continue
		}
		assert.Equal(t, -1, e.node, "entry %d: a row hangs off no node of its own", i)
		assert.Equal(t, m.rows[e.row].FilePath(), e.path)
		assert.Equal(t, nodeIdx(t, m, e.path), m.fileNode(e.path))
	}
}

func TestCollapsingAFileHidesOnlyItsOwnRows(t *testing.T) {
	t.Parallel()

	m := threeFiles(t)
	m.toggleGroup("stacks/blue/compose.yml")

	assert.Equal(t, []string{
		"solo/compose.yml", "solo/compose.yml/nginx",
		"stacks/blue/compose.yml",
		"stacks/green/compose.yml", "stacks/green/compose.yml/redis",
	}, entryPaths(m), "the neighbouring files are untouched")

	// Folding is display-only: nothing left the filtered set.
	assert.Len(t, m.visible, 4)
	assert.Len(t, m.rows, 4)

	m.toggleGroup("stacks/blue/compose.yml")
	assert.Equal(t, threeFilesEntries(), entryPaths(m), "expanding restores exactly what was there")
}

// The cursor is the user's place in the list. Folding the file it was inside
// has exactly one sensible landing spot: that file's header.
func TestCollapsingAFileLandsTheCursorOnThatFile(t *testing.T) {
	t.Parallel()

	m := threeFiles(t)
	m.cursor = 4 // postgres, the second row of stacks/blue
	require.Equal(t, "postgres", m.currentRow().Update.ImageName)

	m.toggleGroup("stacks/blue/compose.yml")
	assert.True(t, cursorOnHeader(m))
	assert.Equal(t, "stacks/blue/compose.yml", m.cursorGroup())
	assert.Nil(t, m.currentRow(), "the cursor must never point into folded-away content")

	// Reopening does not jump the viewport: the cursor stays on the header.
	m.toggleGroup("stacks/blue/compose.yml")
	assert.True(t, cursorOnHeader(m))
	assert.Equal(t, 2, m.cursor)
}

// A row streaming in mid-scan re-sorts the list and rebuilds the groups; the
// cursor has to come out on the same image it went in on.
func TestRebuildAfterAddRowKeepsTheCursorOnTheSameEntry(t *testing.T) {
	t.Parallel()

	m := threeFiles(t)
	m.cursor = 6 // stacks/green → redis, the last entry
	require.Equal(t, "redis", m.currentRow().Update.ImageName)

	// Rows sorting above it, one of them bringing a whole new file.
	m = feed(t, m,
		updateEvent("stacks/blue/compose.yml", "alpine", "3.18", "3.19", "minor"),
		updateEvent("aaa/compose.yml", "busybox", "1.35", "1.36", "minor"),
	)

	require.NotNil(t, m.currentRow())
	assert.Equal(t, "redis", m.currentRow().Update.ImageName)
	assert.Equal(t, "stacks/green/compose.yml", m.cursorGroup())

	// The same holds when the cursor is on a header.
	d := threeFiles(t)
	d.cursor = 2
	require.Equal(t, "stacks/blue/compose.yml", d.cursorGroup())
	d = feed(t, d, updateEvent("aaa/compose.yml", "busybox", "1.35", "1.36", "minor"))
	assert.True(t, cursorOnHeader(d))
	assert.Equal(t, "stacks/blue/compose.yml", d.cursorGroup())
}

// A new row arriving in a folded file must not spring it open.
func TestCollapseStateSurvivesANewRowInTheFile(t *testing.T) {
	t.Parallel()

	m := threeFiles(t)
	m.toggleGroup("stacks/blue/compose.yml")

	m = feed(t, m, updateEvent("stacks/blue/compose.yml", "mariadb", "10", "11", "major"))

	assert.True(t, m.collapsed["stacks/blue/compose.yml"])
	assert.Equal(t, []string{
		"solo/compose.yml", "solo/compose.yml/nginx",
		"stacks/blue/compose.yml",
		"stacks/green/compose.yml", "stacks/green/compose.yml/redis",
	}, entryPaths(m))
	assert.Equal(t, 3, m.groupInfo(nodeIdx(t, m, "stacks/blue/compose.yml"), false).Total,
		"the row is there all the same, waiting under the fold")
}

func TestCursorNodeResolvesRowsToTheirFileNode(t *testing.T) {
	t.Parallel()

	m := threeFiles(t)

	m.cursor = 3 // caddy
	require.Equal(t, "caddy", m.currentRow().Update.ImageName)
	assert.Equal(t, nodeIdx(t, m, "stacks/blue/compose.yml"), m.cursorNode())
	assert.Equal(t, "stacks/blue/compose.yml", m.cursorGroup())

	m.cursor = 5 // the stacks/green header
	assert.Equal(t, nodeIdx(t, m, "stacks/green/compose.yml"), m.cursorNode())
	assert.Equal(t, "stacks/green/compose.yml", m.cursorGroup())

	empty := newTestModel()
	assert.Equal(t, -1, empty.cursorNode())
	assert.Equal(t, "", empty.cursorGroup())
}

func TestNodeRows(t *testing.T) {
	t.Parallel()

	m := threeFiles(t)

	imagesUnder := func(m Model, key string) []string {
		var out []string
		for _, ri := range m.nodeRows(nodeIdx(t, m, key)) {
			out = append(out, m.rows[ri].Update.ImageName)
		}
		sort.Strings(out)
		return out
	}

	assert.Equal(t, []string{"caddy", "postgres"}, imagesUnder(m, "stacks/blue/compose.yml"))
	assert.Equal(t, []string{"redis"}, imagesUnder(m, "stacks/green/compose.yml"))
	assert.Equal(t, []string{"nginx"}, imagesUnder(m, "solo/compose.yml"))

	// Folding is display-only, so it leaves the set intact — this is what keeps
	// space on a header and the header counts collapse-blind.
	folded := threeFiles(t)
	folded.toggleGroup("stacks/blue/compose.yml")
	assert.Equal(t, []string{"caddy", "postgres"}, imagesUnder(folded, "stacks/blue/compose.yml"))

	// The filter, unlike folding, does decide what a group holds.
	filtered := feed(t, threeFiles(t), keyMsg("2")) // major only
	assert.Equal(t, []string{"postgres"}, imagesUnder(filtered, "stacks/blue/compose.yml"))
	assert.NotContains(t, nodeKeys(filtered), "stacks/green/compose.yml")

	assert.Empty(t, m.nodeRows(-1), "no node under the cursor is not a panic")
	assert.Empty(t, m.nodeRows(len(m.nodes)))
}

func TestGroupInfoCountsTheFilesOwnRows(t *testing.T) {
	t.Parallel()

	m := threeFiles(t)
	// space ticks the cursor's file from its header.
	m = feed(t, m, homeKey(), keyMsg("j"), keyMsg("j"), keyMsg(" "))
	require.Equal(t, "stacks/blue/compose.yml", m.cursorGroup())
	require.Equal(t, 2, m.selectedCount())

	blue := m.groupInfo(nodeIdx(t, m, "stacks/blue/compose.yml"), true)
	assert.Equal(t, "stacks/blue/compose.yml", blue.Path)
	assert.Equal(t, "stacks/blue/compose.yml", blue.Label)
	assert.True(t, blue.Cursor)
	assert.Equal(t, 2, blue.Total)
	assert.Equal(t, 2, blue.Shown)
	assert.Equal(t, 2, blue.Selected)

	green := m.groupInfo(nodeIdx(t, m, "stacks/green/compose.yml"), false)
	assert.Equal(t, 1, green.Total)
	assert.Equal(t, 0, green.Selected, "a neighbouring file's ticks are not this file's")

	// A selection the filter hides is still counted, or filtering could conceal
	// a staged write.
	m = feed(t, m, keyMsg("2")) // filter=major: postgres survives, caddy does not
	g := m.groupInfo(nodeIdx(t, m, "stacks/blue/compose.yml"), false)
	assert.Equal(t, 1, g.Shown)
	assert.Equal(t, 2, g.Total)
	assert.Equal(t, 2, g.Selected)
	assert.Contains(t, plainText(m.theme.GroupHeader(g, 80)), "1 of 2 updates · 2 ticked")
}

func TestGroupInfoOnAnInvalidNodeIsEmpty(t *testing.T) {
	t.Parallel()

	m := threeFiles(t)
	for _, idx := range []int{-1, len(m.nodes), len(m.nodes) + 5} {
		g := m.groupInfo(idx, true)
		assert.Equal(t, GroupInfo{Cursor: true}, g, "index %d", idx)
	}
}

// The scan root is named once in the title line, so the headers drop it.
func TestGroupLabelDropsTheScanRoot(t *testing.T) {
	t.Parallel()

	m := threeFiles(t)
	m.opts.Root = "stacks"
	assert.Equal(t, "blue/compose.yml", m.groupInfo(nodeIdx(t, m, "stacks/blue/compose.yml"), false).Label)
	assert.Equal(t, "solo/compose.yml", m.groupInfo(nodeIdx(t, m, "solo/compose.yml"), false).Label,
		"a path outside the root keeps all of itself")
}

func TestLeftOnAHeaderFoldsAndThenStays(t *testing.T) {
	t.Parallel()

	m := threeFiles(t)
	m.cursor = 2 // the stacks/blue header
	require.True(t, cursorOnHeader(m))

	m = feed(t, m, tea.KeyMsg{Type: tea.KeyLeft})
	assert.True(t, m.collapsed["stacks/blue/compose.yml"])
	assert.Equal(t, "stacks/blue/compose.yml", m.cursorGroup(), "the cursor stays put")

	// Folded already: a second ← has nothing to do, and must not unfold.
	m = feed(t, m, tea.KeyMsg{Type: tea.KeyLeft})
	assert.True(t, m.collapsed["stacks/blue/compose.yml"])
	assert.Equal(t, "stacks/blue/compose.yml", m.cursorGroup())
	assert.True(t, cursorOnHeader(m))
}

// ← on a row is the version picker, never a fold: only a header folds on ←.
func TestLeftOnARowNeverFolds(t *testing.T) {
	t.Parallel()

	m := threeFiles(t)
	m.cursor = 4 // postgres
	require.Equal(t, "postgres", m.currentRow().Update.ImageName)

	m = feed(t, m, tea.KeyMsg{Type: tea.KeyLeft})
	assert.False(t, m.collapsed["stacks/blue/compose.yml"])
	require.NotNil(t, m.currentRow())
	assert.Equal(t, "postgres", m.currentRow().Update.ImageName)
}

func TestRightOnAHeaderUnfoldsThenStepsOntoTheFirstRow(t *testing.T) {
	t.Parallel()

	m := threeFiles(t)
	m = foldAll(m, true)
	m.cursor = 1 // the stacks/blue header, everything folded
	require.Equal(t, "stacks/blue/compose.yml", m.cursorGroup())

	// First press opens it, leaving the cursor where it is.
	m = feed(t, m, tea.KeyMsg{Type: tea.KeyRight})
	assert.False(t, m.collapsed["stacks/blue/compose.yml"])
	assert.True(t, cursorOnHeader(m))

	// Second press steps onto its first row.
	m = feed(t, m, tea.KeyMsg{Type: tea.KeyRight})
	require.NotNil(t, m.currentRow())
	assert.Equal(t, "caddy", m.currentRow().Update.ImageName)

	// A file whose rows the cursor cannot step into — the last header of a list
	// folded below it — stays where it is rather than leaking into a neighbour.
	last := threeFiles(t)
	last = foldAll(last, true)
	last.cursor = 0
	last.expandOrChild() // unfold solo
	last.expandOrChild() // onto nginx
	require.Equal(t, "nginx", last.currentRow().Update.ImageName)
}

// → on a row is the version picker too: the cursor stays on that row.
func TestRightOnARowDoesNotMoveTheCursor(t *testing.T) {
	t.Parallel()

	m := threeFiles(t)
	m.cursor = 3 // caddy
	require.Equal(t, "caddy", m.currentRow().Update.ImageName)

	m = feed(t, m, tea.KeyMsg{Type: tea.KeyRight})
	require.NotNil(t, m.currentRow())
	assert.Equal(t, "caddy", m.currentRow().Update.ImageName)
	assert.Equal(t, 3, m.cursor)
}

func TestFoldingOnDegenerateLists(t *testing.T) {
	t.Parallel()

	// Empty list: every fold key is a safe no-op.
	m := newTestModel()
	require.NotPanics(t, func() {
		m.collapseGroup()
		m.expandOrChild()
		m.pageCursor(1)
		m.pageCursor(-1)
		m.toggleGroup("")
		m.toggleGroup("nothing/here.yml")
	})
	assert.Empty(t, m.nodes)
	assert.Equal(t, 0, m.cursor)
	assert.Equal(t, -1, m.cursorNode())

	// A key naming no group must not fold one either.
	one := treeOf(t, "a/compose.yml")
	one.toggleGroup("a")
	assert.Equal(t, []string{"a/compose.yml", "a/compose.yml/img00"}, entryPaths(one),
		"a key that is a prefix but not a file must not fold anything")
}

// Selections live on rows, so nothing about folding may change what is applied.
func TestSelectionsSurviveFolding(t *testing.T) {
	t.Parallel()

	m := threeFiles(t)
	m = tickAll(m)
	require.Equal(t, 4, m.selectedCount())

	m = foldAll(m, true)
	assert.Equal(t, 4, m.selectedCount(), "folding must not shrink what is staged")
	assert.Len(t, m.selectedRows(), 4)

	// a opens the review sheet; enter writes what it lists.
	m = feed(t, m, keyMsg("a"))
	require.Equal(t, phaseReview, m.phase)
	next, cmd := m.Update(keyMsg("enter"))
	m = next.(Model)
	require.NotNil(t, cmd, "a fully folded list must not turn enter into a no-op")
	assert.Equal(t, 4, m.applyActive)
}
