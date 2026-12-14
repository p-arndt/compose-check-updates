package tui

func (m *Model) clampCursor() {
	if len(m.entries) == 0 {
		m.cursor = 0
		m.offset = 0
		return
	}
	m.cursor = min(max(m.cursor, 0), len(m.entries)-1)
}

// currentEntry is the list line under the cursor.
func (m Model) currentEntry() (entry, bool) {
	if m.cursor < 0 || m.cursor >= len(m.entries) {
		return entry{}, false
	}
	return m.entries[m.cursor], true
}

// currentRow is the highlighted row, or nil when the cursor sits on a file
// header — which is what makes every per-row key a no-op there.
func (m Model) currentRow() *Row {
	e, ok := m.currentEntry()
	if !ok || e.kind != entryRow {
		return nil
	}
	return &m.rows[e.row]
}

// cursorGroup is the key of the node the cursor is in, whether it sits on that
// node's header or on a row inside the file it stands for.
func (m Model) cursorGroup() string {
	n := m.cursorNode()
	if n < 0 {
		return ""
	}
	return m.nodes[n].key
}

// toggleGroup folds or unfolds one file's group. Rebuilding
// on the current cursor key is what moves the cursor up onto the header when
// the row it was sitting on has just been folded away.
func (m *Model) toggleGroup(key string) {
	if key == "" {
		return
	}
	if m.collapsed == nil {
		m.collapsed = make(map[string]bool)
	}
	m.collapsed[key] = !m.collapsed[key]
	m.rebuild(m.cursorKey())
	m.syncScroll()
}

func (m *Model) moveCursor(delta int) {
	if len(m.entries) == 0 {
		return
	}
	m.cursor += delta
	m.clampCursor()
	m.syncScroll()
}

// lineBlank marks a display line that holds no entry.
const lineBlank = -1

// layoutLines lays the entries out as display lines, with a blank line ahead of
// every group but the first. Two folded groups in a row stay together: a blank
// between bare headers would double-space a list that was folded to be short.
func (m *Model) layoutLines() {
	m.lines = m.lines[:0]
	for i, e := range m.entries {
		if e.kind == entryHeader && i > 0 && m.entries[i-1].kind == entryRow {
			m.lines = append(m.lines, lineBlank)
		}
		m.lines = append(m.lines, i)
	}
}

// lineOf is the display line an entry is drawn on, or -1 for an index that is
// not in the list.
func (m Model) lineOf(entryIdx int) int {
	if entryIdx < 0 || entryIdx >= len(m.entries) {
		return -1
	}
	// Lines are sorted by entry index with at most one blank per entry, so the
	// entry sits at its own index or up to that many lines further down.
	for l := entryIdx; l < len(m.lines); l++ {
		if m.lines[l] == entryIdx {
			return l
		}
	}
	return -1
}

// pageCursor moves the cursor a screenful of display lines, not of entries: the
// blank lines between groups take room too, and a page counted in entries
// would jump past rows that were never on screen.
func (m *Model) pageCursor(dir int) {
	if len(m.entries) == 0 {
		return
	}
	line := m.lineOf(m.cursor)
	target := min(max(line+dir*m.listHeight(), 0), len(m.lines)-1)
	// A blank line holds nothing to stand on. The page stops one line short of
	// it, so nothing scrolls past unseen — unless that is where the cursor
	// already is, and then it steps over. A blank is never the first or the
	// last line, so both neighbours exist.
	if m.lines[target] == lineBlank {
		if target-dir != line {
			target -= dir
		} else {
			target += dir
		}
	}
	m.cursor = m.lines[target]
	m.clampCursor()
	m.syncScroll()
}

// syncScroll nudges the window just far enough to keep the cursor on screen,
// rather than recentring, so paging feels like a terminal pager.
func (m *Model) syncScroll() {
	h := m.listHeight()
	total := len(m.lines)

	if total <= h {
		m.offset = 0
		return
	}

	ci := min(max(m.cursor, 0), len(m.entries)-1)
	line := m.lineOf(ci)

	// The file header above the cursor row should stay visible together with it,
	// so a row never appears detached from the file it belongs to.
	top := line
	if ci > 0 && m.entries[ci].kind == entryRow && m.entries[ci-1].kind == entryHeader {
		top = line - 1
	}

	if top < m.offset {
		m.offset = top
	}
	if line >= m.offset+h {
		m.offset = line - h + 1
	}
	m.offset = max(min(m.offset, total-h), 0)
}

// moveIssueCursor walks the issues pane by whole issues, not by wrapped lines.
func (m *Model) moveIssueCursor(delta int) {
	m.issueCursor += delta
	m.syncIssueScroll() // clamps the cursor as well
}

// syncIssueScroll keeps the highlighted issue on screen, pinning its first line
// to the top when the entry alone is taller than the pane.
func (m *Model) syncIssueScroll() {
	if len(m.scanErrs) == 0 {
		m.issueCursor, m.issueOffset = 0, 0
		return
	}
	m.issueCursor = min(max(m.issueCursor, 0), len(m.scanErrs)-1)

	starts, total := m.issueOffsets()
	h := m.listHeight()
	if total <= h {
		m.issueOffset = 0
		return
	}

	top := starts[m.issueCursor]
	bottom := total
	if m.issueCursor+1 < len(starts) {
		bottom = starts[m.issueCursor+1]
	}

	if top < m.issueOffset {
		m.issueOffset = top
	}
	if bottom > m.issueOffset+h {
		m.issueOffset = bottom - h
	}
	m.issueOffset = max(min(m.issueOffset, top, total-h), 0)
}
