package tui

import (
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// plainText strips styling so a header can be asserted on as text. It is
// deliberately independent of render_test.go's helper: these tests must not
// break when the palette moves.
var groupAnsi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func plainText(s string) string { return groupAnsi.ReplaceAllString(s, "") }

// headerText is plainText with the padding a header gets to fill its bar trimmed.
func headerText(s string) string { return strings.TrimRight(plainText(s), " ") }

// displayIndex maps a visible-row index to its line in the rendered list, or -1
// when the row's group is collapsed and it is not on screen at all.
func displayIndex(m Model, vi int) int {
	ri := m.visible[vi]
	for i, e := range m.entries {
		if e.kind == entryRow && e.row == ri {
			return m.lineOf(i)
		}
	}
	return -1
}

func homeKey() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyHome} }
func endKey() tea.KeyMsg  { return tea.KeyMsg{Type: tea.KeyEnd} }

// entryPaths flattens the rendered/navigable list into "path" for a header and
// "path/image" for a row, which is what the collapse tests reason about.
func entryPaths(m Model) []string {
	var out []string
	for _, e := range m.entries {
		if e.kind == entryHeader {
			out = append(out, e.path)
			continue
		}
		out = append(out, e.path+"/"+m.rows[e.row].Update.ImageName)
	}
	return out
}

// cursorOnHeader reports whether the cursor sits on a group header.
func cursorOnHeader(m Model) bool {
	e, ok := m.currentEntry()
	return ok && e.kind == entryHeader
}

// twoGroups is two files of two rows each, with the cursor on the first file's
// header: these tests are about headers and folding, and a session starts one
// line further down, on the first row.
func twoGroups(t *testing.T) Model {
	t.Helper()
	m := newTestModel()
	return feed(t, m,
		updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"),
		updateEvent("a/compose.yml", "postgres", "15", "16", "major"),
		updateEvent("b/compose.yml", "redis", "7.0", "7.2", "minor"),
		updateEvent("b/compose.yml", "traefik", "2.9", "3.0", "major"),
		homeKey(),
	)
}

func TestHeadersAreEntriesAndCollapseHidesOnlyRows(t *testing.T) {
	t.Parallel()

	m := twoGroups(t)
	require.Equal(t, []string{
		"a/compose.yml", "a/compose.yml/caddy", "a/compose.yml/postgres",
		"b/compose.yml", "b/compose.yml/redis", "b/compose.yml/traefik",
	}, entryPaths(m))

	m = feed(t, m, keyMsg("enter")) // the cursor is on a/compose.yml's header
	assert.Equal(t, []string{
		"a/compose.yml",
		"b/compose.yml", "b/compose.yml/redis", "b/compose.yml/traefik",
	}, entryPaths(m))

	// The rows are hidden, not dropped: the filtered set is untouched.
	assert.Len(t, m.visible, 4)
	assert.Len(t, m.rows, 4)
}

// space ticks and enter folds: two keys with two jobs. A header's space reaches
// everything beneath it; its enter only folds, and folding selects nothing.
func TestSpaceOnHeaderTicksTheSubtreeAndEnterFolds(t *testing.T) {
	t.Parallel()

	m := twoGroups(t)

	m = feed(t, m, keyMsg(" ")) // cursor on a/compose.yml's header: ticks both rows
	assert.Equal(t, 2, m.selectedCount(), "space on a header ticks everything under it")
	assert.False(t, m.collapsed["a/compose.yml"], "space must not fold")

	m = feed(t, m, keyMsg(" ")) // all of it ticked now: space clears it
	assert.Equal(t, 0, m.selectedCount())

	m = feed(t, m, keyMsg("enter")) // enter folds
	assert.True(t, m.collapsed["a/compose.yml"])
	assert.Equal(t, 0, m.selectedCount(), "folding must not select anything")

	m = feed(t, m, keyMsg("enter")) // and unfolds again
	assert.False(t, m.collapsed["a/compose.yml"])
}

func TestSpaceOnRowTicksOnlyThatRow(t *testing.T) {
	t.Parallel()

	m := twoGroups(t)

	m = feed(t, m, keyMsg("j"), keyMsg(" ")) // onto a/caddy, then tick it
	assert.Equal(t, 1, m.selectedCount())
	assert.False(t, m.collapsed["a/compose.yml"])
}

func TestCollapseStateSurvivesNewRowsAndResorts(t *testing.T) {
	t.Parallel()

	m := twoGroups(t)
	m = feed(t, m, keyMsg("enter")) // fold a/compose.yml
	require.True(t, m.collapsed["a/compose.yml"])

	// A row streaming into the folded group mid-scan must not re-expand it.
	m = feed(t, m, updateEvent("a/compose.yml", "alpine", "3.18", "3.19", "minor"))
	assert.True(t, m.collapsed["a/compose.yml"])
	assert.Equal(t, []string{
		"a/compose.yml",
		"b/compose.yml", "b/compose.yml/redis", "b/compose.yml/traefik",
	}, entryPaths(m))

	// Neither must a re-sort caused by a row sorting above everything.
	m = feed(t, m, updateEvent("0/compose.yml", "nginx", "1.24", "1.25", "minor"))
	assert.True(t, m.collapsed["a/compose.yml"])

	// Nor a filter change, which rebuilds the whole list.
	m = feed(t, m, keyMsg("2"))
	assert.True(t, m.collapsed["a/compose.yml"])
}

func TestNavigationSkipsHiddenRows(t *testing.T) {
	t.Parallel()

	m := twoGroups(t)
	m = feed(t, m, keyMsg("enter")) // fold the first group
	require.True(t, cursorOnHeader(m))

	// Down from a collapsed header lands on the NEXT group's header.
	m = feed(t, m, keyMsg("j"))
	require.True(t, cursorOnHeader(m))
	assert.Equal(t, "b/compose.yml", m.cursorGroup())

	// And back up again, never into the folded interior.
	m = feed(t, m, keyMsg("k"))
	assert.Equal(t, "a/compose.yml", m.cursorGroup())
	assert.True(t, cursorOnHeader(m))
}

func TestNavigationStaysInRangeWithEverythingFolded(t *testing.T) {
	t.Parallel()

	m := twoGroups(t)
	m = feed(t, m, keyMsg("enter"), keyMsg("j"), keyMsg("enter")) // fold both files
	require.Equal(t, []string{"a/compose.yml", "b/compose.yml"}, entryPaths(m))
	assert.True(t, cursorOnHeader(m))
	assert.Equal(t, "b/compose.yml", m.cursorGroup(), "the cursor stays on the group it folded")

	for _, k := range []string{"j", "j", "j", "k", "k", "k"} {
		m = feed(t, m, keyMsg(k))
		require.True(t, m.cursor >= 0 && m.cursor < len(m.entries))
	}
	m = feed(t, m, homeKey())
	assert.Equal(t, 0, m.cursor)
	m = feed(t, m, endKey())
	assert.Equal(t, len(m.entries)-1, m.cursor)

	// ← folds and → unfolds as well, and neither does anything twice.
	m = feed(t, m, keyMsg("right"), keyMsg("left"), keyMsg("left"))
	assert.True(t, m.collapsed["b/compose.yml"])
	m = feed(t, m, keyMsg("right"))
	assert.False(t, m.collapsed["b/compose.yml"])
	assert.Len(t, m.entries, 4)
}

// THE correctness requirement: collapsing is a display operation. A selection
// made before folding must still be applied.
func TestSelectionsInsideACollapsedGroupStillApply(t *testing.T) {
	t.Parallel()

	m := twoGroups(t)
	m = feed(t, m, keyMsg("j"), keyMsg(" ")) // select a/caddy
	require.Equal(t, 1, m.selectedCount())

	m = feed(t, m, keyMsg("k"), keyMsg("enter")) // back onto the header, fold the group holding it
	require.True(t, m.collapsed["a/compose.yml"])

	// Hidden, but still counted and still actionable.
	assert.Equal(t, 1, m.selectedCount())
	require.Len(t, m.selectedRows(), 1)
	assert.Equal(t, "caddy", m.selectedRows()[0].Update.ImageName)
	assert.True(t, m.selectedRows()[0].Actionable())

	// And still applied: a opens the review sheet, which lists the folded row too,
	// and enter writes it.
	m = feed(t, m, keyMsg("a"))
	require.Equal(t, phaseReview, m.phase)
	next, cmd := m.Update(keyMsg("enter"))
	m = next.(Model)
	require.NotNil(t, cmd, "a folded selection must not turn enter into a no-op")
	assert.Equal(t, phaseApplying, m.phase)
	assert.Equal(t, 1, m.applyActive)

	m = feed(t, m, applyResultMsg{key: rowKey(*rowFor(t, m, "caddy"))})
	assert.Equal(t, RowApplied, rowFor(t, m, "caddy").State)
	require.Len(t, m.affectedFiles(), 1)
	assert.Equal(t, "a/compose.yml", m.affectedFiles()[0].FilePath)
}

// space on a header is scoped to that file, but within it it is deliberately
// collapse-blind: it ticks every row the *filter* shows, folded or not. The
// header's counts are what make the folded ones visible.
func TestSpaceOnAFoldedHeaderTicksItsHiddenRows(t *testing.T) {
	t.Parallel()

	m := twoGroups(t)
	m = feed(t, m, keyMsg("enter")) // fold a/compose.yml, the cursor's group
	m = feed(t, m, keyMsg(" "))

	assert.Equal(t, 2, m.selectedCount(), "folding must not shrink what space ticks")
	assert.Len(t, m.selectedRows(), 2)

	g := m.groupInfo(nodeIdx(t, m, "a/compose.yml"), false)
	assert.Equal(t, 2, g.Selected)
	assert.Contains(t, plainText(m.theme.GroupHeader(g, 80)), "2 updates · 2 ticked")

	// Both of them are inside the folded group: the fold hid them from the list,
	// not from space.
	for _, r := range m.selectedRows() {
		assert.Equal(t, "a/compose.yml", r.FilePath())
	}

	// The second file is reached by moving to it, and a second space unticks the
	// file it is pointed at and no other.
	m = feed(t, m, keyMsg("j"), keyMsg(" "))
	assert.Equal(t, 4, m.selectedCount())

	m = feed(t, m, keyMsg(" "))
	assert.Equal(t, 2, m.selectedCount(), "space unticks the cursor's file only")
	m = feed(t, m, keyMsg("k"), keyMsg(" "))
	assert.Equal(t, 0, m.selectedCount())
}

// A file with some rows ticked is completed by space, not cleared: the key
// only unticks once there is nothing left to tick.
func TestSpaceOnAPartlyTickedHeaderTicksTheRest(t *testing.T) {
	t.Parallel()

	m := twoGroups(t)
	m = feed(t, m, keyMsg("j"), keyMsg(" "), keyMsg("k")) // tick caddy, back onto the header
	require.Equal(t, 1, m.selectedCount())

	m = feed(t, m, keyMsg(" "))
	assert.Equal(t, 2, m.selectedCount())
	assert.Contains(t, m.statusText, "a/compose.yml", "the status line names the file")
}

func TestGroupHeaderRendersCountsAndArrow(t *testing.T) {
	t.Parallel()

	th := DefaultTheme()
	// The header spans the width: arrow, path, counts, then a rule to the edge.
	header := func(g GroupInfo) string {
		t.Helper()
		out := headerText(th.GroupHeader(g, 60))
		require.Equal(t, 60, lipgloss.Width(out), "a header runs the full width: %q", out)
		text, rule, ok := strings.Cut(out, " ─")
		require.True(t, ok, "no rule in %q", out)
		require.Empty(t, strings.Trim(rule, "─"), "nothing but rule after the counts: %q", out)
		return text
	}

	expanded := header(GroupInfo{
		Path: "tests/folder1/compose.yaml", Label: "tests/folder1/compose.yaml",
		Shown: 2, Total: 2, Selected: 1,
	})
	assert.Equal(t, "▾ tests/folder1/compose.yaml  2 updates · 1 ticked", expanded)

	collapsed := header(GroupInfo{
		Path: "tests/folder1/compose.yaml", Label: "tests/folder1/compose.yaml",
		Shown: 2, Total: 2, Selected: 1, Collapsed: true,
	})
	assert.Equal(t, "▸ tests/folder1/compose.yaml  2 updates · 1 ticked", collapsed)

	// The cursor is the highlight bar alone: it adds no marker of its own.
	onCursor := header(GroupInfo{
		Path: "tests/folder1/compose.yaml", Label: "tests/folder1/compose.yaml",
		Shown: 2, Total: 2, Selected: 1, Cursor: true,
	})
	assert.Equal(t, expanded, onCursor)

	// Rows the filter hides are still accounted for, so the header never claims
	// the file has fewer updates than it does.
	filtered := header(GroupInfo{
		Path: "a/compose.yml", Label: "a/compose.yml",
		Shown: 1, Total: 5, Selected: 3, Collapsed: true,
	})
	assert.Equal(t, "▸ a/compose.yml  1 of 5 updates · 3 ticked", filtered)

	// Nothing ticked is not worth a word.
	assert.Equal(t, "▾ a.yml  1 update", header(GroupInfo{Path: "a.yml", Label: "a.yml", Shown: 1, Total: 1}))
}

// The key is identity only: it is the label that reaches the screen.
func TestGroupHeaderPrintsTheLabelNotTheKey(t *testing.T) {
	t.Parallel()

	out := headerText(DefaultTheme().GroupHeader(GroupInfo{
		Path: "stacks/blue/compose.yml", Label: "blue/compose.yml", Shown: 2, Total: 2,
	}, 80))
	assert.True(t, strings.HasPrefix(out, "▾ blue/compose.yml "), out)
	assert.NotContains(t, out, "stacks/blue")
}

func TestGroupHeaderNeverExceedsWidthAndSurvivesTinyTerminals(t *testing.T) {
	t.Parallel()

	th := DefaultTheme()
	g := GroupInfo{
		Path:  "some/deeply/nested/path/docker-compose.yml",
		Label: "some/deeply/nested/path/docker-compose.yml",
		Shown: 3, Total: 5, Selected: 2,
	}

	for _, w := range []int{0, 1, 5, 20, 21, 40, 120} {
		for _, cursor := range []bool{false, true} {
			g.Cursor = cursor
			out := th.GroupHeader(g, w)
			assert.NotContains(t, out, "\n", "headers are one line")
			assert.LessOrEqual(t, lipgloss.Width(out), clampWidth(w), "width %d", w)
		}
	}

	// Too narrow for path and counts both: the path gives way from the left, and
	// the counts — what the header is read for — stay whole.
	narrow := headerText(th.GroupHeader(g, 40))
	assert.True(t, strings.HasPrefix(narrow, "▾ …"), narrow)
	assert.True(t, strings.HasSuffix(narrow, "ompose.yml  3 of 5 updates · 2 ticked"), narrow)
}

func TestGroupInfoCountsSelectionsHiddenByTheFilter(t *testing.T) {
	t.Parallel()

	m := twoGroups(t)
	m = tickAll(m)
	m = feed(t, m, keyMsg("2")) // the major tab: a/compose.yml shows only postgres

	g := m.groupInfo(nodeIdx(t, m, "a/compose.yml"), false)
	assert.Equal(t, 1, g.Shown)
	assert.Equal(t, 2, g.Total)
	assert.Equal(t, 2, g.Selected, "a selection the filter hides must still be reported")
}

func TestDisplayIndexAndWindowStayConsistentWhenCollapsed(t *testing.T) {
	t.Parallel()

	m := twoGroups(t)
	m.width, m.height = 80, 24

	// Expanded: every visible row maps to the display line that draws it, and
	// the two groups are one blank line apart.
	for vi := range m.visible {
		di := displayIndex(m, vi)
		require.GreaterOrEqual(t, di, 0)
		e := m.entries[m.lines[di]]
		require.Equal(t, entryRow, e.kind)
		require.Equal(t, m.visible[vi], e.row)
	}
	require.Equal(t, len(m.entries)+1, len(m.lines))
	lines := strings.Split(m.listView(), "\n")
	require.Len(t, lines, len(m.lines))
	assert.Empty(t, lines[3], "a blank line sets the second file apart from the first")
	assert.Contains(t, plainText(lines[4]), "▾ b/compose.yml")

	m = feed(t, m, keyMsg("enter")) // fold a/compose.yml
	// Two bare headers in a row need no blank between them.
	assert.Equal(t, 4, len(m.lines))
	// Its rows are no longer rendered at all.
	assert.Equal(t, -1, displayIndex(m, 0))
	assert.Equal(t, -1, displayIndex(m, 1))
	// The survivors still map onto the exact lines the window draws.
	lines = strings.Split(m.listView(), "\n")
	require.Len(t, lines, 4)
	for vi := 2; vi < len(m.visible); vi++ {
		di := displayIndex(m, vi)
		require.GreaterOrEqual(t, di, 0)
		assert.Contains(t, plainText(lines[di-m.offset]), m.rows[m.visible[vi]].Update.ImageName)
	}
}

func TestScrollingKeepsTheCursorVisibleWithGroupsCollapsed(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	for _, p := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		m = feed(t, m,
			updateEvent(p+"/compose.yml", "caddy", "2.7", "2.8", "minor"),
			updateEvent(p+"/compose.yml", "redis", "7.0", "7.2", "minor"),
		)
	}
	m.width, m.height = 80, 12 // a list window far shorter than 21 entries
	m.syncScroll()

	h := m.listHeight()
	require.Less(t, h, len(m.entries))

	// The window scrolls by display lines — entries plus the blank lines between
	// groups — so that is what the cursor has to be inside of.
	assertCursorVisible := func(m Model) {
		t.Helper()
		line := m.lineOf(m.cursor)
		require.GreaterOrEqual(t, line, m.offset)
		require.Less(t, line, m.offset+m.listHeight())
		require.LessOrEqual(t, len(strings.Split(m.listView(), "\n")), m.listHeight())
	}

	for i := 0; i < len(m.entries)+3; i++ {
		m = feed(t, m, keyMsg("j"))
		assertCursorVisible(m)
	}
	// Folding under a scrolled window must not strand the offset past the end.
	m = foldAll(m, true)
	assertCursorVisible(m)
	assert.LessOrEqual(t, m.offset, max(len(m.lines)-m.listHeight(), 0))

	for i := 0; i < len(m.entries)+3; i++ {
		m = feed(t, m, keyMsg("k"))
		assertCursorVisible(m)
	}
	m = foldAll(m, false)
	assertCursorVisible(m)
}

func TestCollapseOnDegenerateLists(t *testing.T) {
	t.Parallel()

	// Empty list: every fold key must be a safe no-op.
	m := newTestModel()
	m = feed(t, m, keyMsg("enter"), keyMsg("left"), keyMsg("right"), keyMsg(" "))
	assert.Empty(t, m.entries)
	assert.Equal(t, 0, m.cursor)
	assert.Nil(t, m.currentRow())
	assert.Equal(t, "", m.cursorGroup())

	// A single group: folding leaves exactly its header behind.
	m = newTestModel()
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"))
	m = feed(t, m, keyMsg("k"), keyMsg("enter"))
	assert.Equal(t, []string{"a/compose.yml"}, entryPaths(m))
	assert.Equal(t, 0, m.cursor)
	assert.NotEmpty(t, m.listView())

	// Folding a group the filter has emptied out leaves nothing to point at.
	m = feed(t, m, keyMsg("2")) // filter=major, this minor row drops out
	assert.Empty(t, m.entries)
	assert.Equal(t, 0, m.cursor)
	m = feed(t, m, keyMsg("enter"), keyMsg("j"), keyMsg("k"))
	assert.Equal(t, 0, m.cursor)
}

// The blank lines between groups are display lines the cursor never stands on,
// so the window has to be reckoned in lines while the cursor counts entries.
// Whatever the size and wherever the cursor goes — by step, page, wheel or
// jump — the frame is exactly the terminal's height and the cursor is in it.
func TestFrameHeightAndCursorHoldAcrossSizesWithSpacedGroups(t *testing.T) {
	t.Parallel()

	build := func(w, h int) Model {
		m := newTestModel()
		for i, p := range []string{"a", "b", "c", "d", "e", "f"} {
			m = feed(t, m, updateEvent(p+"/compose.yml", "caddy", "2.7", "2.8", "minor"))
			if i%2 == 0 {
				m = feed(t, m, updateEvent(p+"/compose.yml", "redis", "7.0", "8.0", "major"))
			}
		}
		return feed(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	}

	check := func(m Model, what string) {
		t.Helper()
		require.Equal(t, m.viewHeight(), frameHeight(m.View()), "%dx%d %s: frame height", m.width, m.height, what)
		require.LessOrEqual(t, len(strings.Split(m.listView(), "\n")), m.listHeight(),
			"%dx%d %s: the list overran its window", m.width, m.height, what)
		line := m.lineOf(m.cursor)
		require.GreaterOrEqual(t, line, m.offset, "%dx%d %s: cursor above the window", m.width, m.height, what)
		require.Less(t, line, m.offset+m.listHeight(), "%dx%d %s: cursor below the window", m.width, m.height, what)
		require.NotEqual(t, lineBlank, m.lines[line])
	}

	wheel := func(b tea.MouseButton) tea.MouseMsg { return tea.MouseMsg{Button: b} }

	for _, w := range []int{80, 120} {
		for h := 8; h <= 30; h++ {
			m := build(w, h)
			check(m, "start")

			for i := 0; i < len(m.entries)+2; i++ {
				m = feed(t, m, keyMsg("j"))
				check(m, "j")
			}
			require.Equal(t, len(m.entries)-1, m.cursor)
			for i := 0; i < len(m.entries)+2; i++ {
				m = feed(t, m, keyMsg("k"))
				check(m, "k")
			}
			require.Equal(t, 0, m.cursor)

			// Paging reaches both ends, and never carries an entry past unseen:
			// between the last line one page showed and the first of the next
			// there is at most the blank that separates two groups.
			for i := 0; i < len(m.lines) && m.cursor < len(m.entries)-1; i++ {
				shown, window := m.offset+m.listHeight(), m.listHeight()
				before := m.cursor
				m = feed(t, m, tea.KeyMsg{Type: tea.KeyPgDown})
				check(m, "pgdown")
				require.Greater(t, m.cursor, before, "%dx%d: pgdown must make progress", w, h)
				// The stacked panel is taller on a row than on a header, so on a
				// narrow terminal the window itself can change size under a page.
				if m.listHeight() != window {
					continue
				}
				for l := shown; l < m.offset; l++ {
					require.Equal(t, lineBlank, m.lines[l], "%dx%d: pgdown skipped entry line %d", w, h, l)
				}
			}
			require.Equal(t, len(m.entries)-1, m.cursor, "%dx%d: pgdown reaches the end", w, h)
			for i := 0; i < len(m.lines) && m.cursor > 0; i++ {
				before := m.cursor
				m = feed(t, m, tea.KeyMsg{Type: tea.KeyPgUp})
				check(m, "pgup")
				require.Less(t, m.cursor, before, "%dx%d: pgup must make progress", w, h)
			}
			require.Equal(t, 0, m.cursor, "%dx%d: pgup reaches the top", w, h)

			for i := 0; i < len(m.entries)+2; i++ {
				m = feed(t, m, wheel(tea.MouseButtonWheelDown))
				check(m, "wheel down")
			}
			require.Equal(t, len(m.entries)-1, m.cursor)
			for i := 0; i < 5; i++ {
				m = feed(t, m, wheel(tea.MouseButtonWheelUp))
				check(m, "wheel up")
			}

			m = feed(t, m, homeKey())
			check(m, "home")
			m = feed(t, m, endKey())
			check(m, "end")
			m = foldAll(m, true)
			check(m, "collapse all")
			m = foldAll(m, false)
			check(m, "expand all")
			m = feed(t, m, keyMsg("2"))
			check(m, "filter")
		}
	}
}
