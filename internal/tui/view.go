package tui

import (
	"errors"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/lipgloss"
)

// topChrome is the fixed block above the pane: the title line, the filter tabs,
// their rule and a blank line (see headerLines). It must never change height —
// listHeight is derived from this number.
const topChrome = 4

// minViewHeight is the shortest frame we will draw. Bubble Tea renders once
// before the first WindowSizeMsg, so height is legitimately 0 on that frame.
const minViewHeight = 8

// viewHeight is the number of terminal rows the frame occupies — always all of
// them, so the footer sits on the last row instead of floating in the middle of
// a tall terminal.
func (m Model) viewHeight() int { return max(m.height, minViewHeight) }

func (m Model) View() string {
	if m.phase == phaseDone && m.err != nil {
		return ""
	}

	top := make([]string, 0, topChrome+m.listHeight())
	top = append(top, m.headerLines()...)
	top = append(top, strings.Split(m.paneView(), "\n")...)

	return strings.Join(m.frame(top, m.footerLines()), "\n")
}

// frame forces the rendered frame to exactly viewHeight lines, padding the gap
// above the bottom chrome so the footer lands on the final row. One line too
// many scrolls the alt screen and the UI shakes on every keypress.
func (m Model) frame(top, bottom []string) []string {
	h := m.viewHeight()
	// The bottom chrome is the way out of every state, so it is what survives a
	// terminal too short to hold everything.
	if len(bottom) > h {
		bottom = bottom[len(bottom)-h:]
	}
	room := h - len(bottom)
	if len(top) > room {
		top = top[:room]
	}

	// One style for the whole frame: fit builds a fresh one per call, and this
	// runs for every line on every keypress.
	trim := lipgloss.NewStyle().MaxWidth(clampWidth(m.width))
	out := make([]string, 0, h)
	for _, l := range top {
		out = append(out, trim.Render(l))
	}
	// Padding, never negative: room is >= len(top) by the clamp above.
	for len(out) < room {
		out = append(out, "")
	}
	for _, l := range bottom {
		out = append(out, trim.Render(l))
	}
	return out
}

// bottomHeight is len(footerLines()) without rendering them, which listHeight
// asks for several times per frame and on every scroll.
func (m Model) bottomHeight() int { return 2 } // the rule and the state/hint line

// paneView is the middle of the frame: the list, and beside it the sidebar for
// whatever the cursor is on. The issues pane takes the whole width, being a
// report about the scan rather than about one image.
func (m Model) paneView() string {
	// Drawn where the boxes are rather than over them: a terminal cannot float
	// anything, and a half-overwritten list reads worse than a replaced one.
	if m.showHelp {
		return m.helpDialog()
	}
	if m.phase == phaseReview {
		return m.reviewView(clampWidth(m.width), m.fullPaneHeight())
	}
	if m.showIssues {
		return m.issuesView()
	}
	if m.showNotes {
		return m.notesView()
	}

	// Below the two-column width the sidebar stacks under the list rather than
	// disappearing: it is the only way to reach a per-image target or a cap.
	if m.sidebarPlacement() == sidebarStacked {
		lines := strings.Split(m.listView(), "\n")
		// Padded to the height the list was given, so the panel sits on the same
		// row whatever the list happens to hold.
		for len(lines) < m.listHeight() {
			lines = append(lines, "")
		}
		return strings.Join(append(lines, m.stackedSidebar()...), "\n")
	}

	side := sidebarWidth(m.width)
	if side == 0 {
		return m.listView()
	}

	// The list is not framed, so it runs the full height of the pane; only the
	// panel beside it spends two of those rows on its border.
	h := m.listHeight()
	left := strings.Split(m.listView(), "\n")

	return m.joinColumns(left, m.sidebarLines(side-boxChrome, h-2), m.listWidth(), h)
}

// listWidth is the width available inside the left box, once the sidebar, the gap
// and both of the box's border columns have taken their share.
func (m Model) listWidth() int {
	side := sidebarWidth(m.width)
	if side == 0 {
		return clampWidth(m.width)
	}
	return clampWidth(m.width) - side - sidebarGutter - 1
}

// hintBindings is the footer's key set for whatever currently has the keyboard,
// so it never advertises a key that would be thrown away.
func (m Model) hintBindings() []key.Binding {
	hints, _ := m.hintSet()
	return hints
}

// hintSet is hintBindings plus the order the hints give way in on a footer too
// narrow for all of them: indices into the set, first to go first. Only the
// list has an opinion; every other set is short and loses its tail.
func (m Model) hintSet() (hints []key.Binding, drop []int) {
	fromTheEnd := func(hints []key.Binding) ([]key.Binding, []int) {
		drop := make([]int, 0, len(hints))
		for i := len(hints) - 1; i >= 0; i-- {
			drop = append(drop, i)
		}
		return hints, drop
	}

	if m.showHelp {
		return fromTheEnd(m.keys.HelpHints())
	}
	// Ahead of the focus: the pane can be opened from the detail column, which
	// keeps the focus it had for when the pane closes again.
	if m.showNotes {
		return fromTheEnd(m.keys.NotesHints())
	}
	if m.phase == phaseReview {
		return fromTheEnd(m.keys.ReviewHints())
	}
	if m.showIssues {
		return fromTheEnd(m.keys.IssueHints())
	}

	switch m.phase {
	case phaseApplying:
		return fromTheEnd(m.keys.ApplyHints())
	case phaseRestartPrompt, phaseRestarting:
		return fromTheEnd(m.keys.RestartHints())
	}

	if m.focus == focusSide {
		return fromTheEnd(m.keys.SideHints())
	}
	e, ok := m.currentEntry()
	if !ok {
		return fromTheEnd(m.keys.EmptyHints())
	}
	onHeader := e.kind == entryHeader
	return m.keys.listHints(onHeader, onHeader && m.collapsed[e.path],
		m.phase == phaseBrowsing, len(m.scanErrs) > 0)
}

// helpDialog is the `?` view: the whole key set as one small panel, in a box
// centred over the pane. A dialog rather than a taller footer, which would
// shove the list off the top of the screen.
func (m Model) helpDialog() string {
	h := m.fullPaneHeight()
	avail := clampWidth(m.width) - boxChrome

	panel := m.theme.HelpPanel(m.keys.HelpEntries(len(m.scanErrs) > 0), m.keys.HelpJump(), avail)
	title := m.theme.accent().Render("keys")
	closing := m.theme.dim().Render("? or esc closes this")

	// The keys are what the dialog is for, so the title and the blank lines are
	// what a short terminal gives up first. The closing line stays as long as
	// there are two lines at all.
	room := max(h-2, 1)
	var body []string
	switch {
	case len(panel)+4 <= room:
		body = append([]string{title, ""}, panel...)
		body = append(body, "", closing)
	case len(panel)+1 <= room:
		body = append(append(body, panel...), closing)
	case room >= 2:
		body = append(append(body, panel[:room-1]...), closing)
	default:
		body = panel[:room]
	}

	inner := 0
	for _, l := range body {
		inner = max(inner, lipgloss.Width(l))
	}
	inner = min(inner, avail)

	box := m.theme.Box(body, inner, len(body), true)

	// Centred and pushed down far enough to read as a dialog over the pane rather
	// than as the pane having changed shape.
	indent := strings.Repeat(" ", max((clampWidth(m.width)-inner-boxChrome)/2, 0))
	out := make([]string, 0, h)
	for i := 0; i < max((h-len(box))/2, 0); i++ {
		out = append(out, "")
	}
	for _, l := range box {
		out = append(out, indent+l)
	}
	for len(out) < h {
		out = append(out, "")
	}
	return strings.Join(out[:h], "\n")
}

// fullPaneHeight is every row between the top chrome and the footer, for the
// views that replace the whole pane rather than drawing inside its boxes.
func (m Model) fullPaneHeight() int {
	// Such a view replaces the stacked panel as well, so its rows are free too.
	return m.listHeight() + m.stackedSidebarHeight()
}

// status renders one status line, truncated with an ellipsis before styling so a
// long error is visibly cut and can never wrap into a second row.
func (m Model) status(kind StatusKind, text string) string {
	return m.theme.Status(kind, truncatePlain(text, clampWidth(m.width)-2))
}

// listHeight is how many list lines fit: whatever the fixed chrome leaves over,
// which keeps the frame exactly as tall as the terminal. The panel beside the
// list costs it nothing — the list has no border of its own to pay for.
func (m Model) listHeight() int {
	h := m.viewHeight() - topChrome - m.bottomHeight()
	// The stacked panel is drawn inside the pane, so its rows come out of the same
	// budget.
	h -= m.stackedSidebarHeight()
	return max(h, 1)
}

func (m Model) listView() string {
	if len(m.entries) == 0 {
		return m.theme.Empty(m.emptyText(), m.listWidth())
	}

	h := m.listHeight()
	offset := max(min(m.offset, len(m.lines)-h), 0)
	end := min(offset+h, len(m.lines))
	w := m.listWidth()

	// Display lines are one row each, so the window is a plain slice and a list
	// far longer than the terminal costs no more to draw than a short one.
	cols := measureCols(m.rows, m.visible)
	indent := strings.Repeat(" ", groupRowIndent)
	lines := make([]string, 0, end-offset)
	for _, i := range m.lines[offset:end] {
		if i == lineBlank {
			lines = append(lines, "")
			continue
		}
		e := m.entries[i]
		if e.kind == entryHeader {
			lines = append(lines, m.theme.GroupHeader(m.groupInfo(e.node, i == m.cursor), w))
			continue
		}
		// A row sits in from its file's header. The indent is part of the cursor
		// bar, so the highlight runs the full width on a row as it does on a header.
		row := m.theme.rowLine(m.rows[e.row], false, w-groupRowIndent, cols)
		lines = append(lines, m.theme.bar(indent+row, w, i == m.cursor))
	}

	return strings.Join(lines, "\n")
}

// issueParts splits a collected issue into its message and its attributes. Only
// captured slog records carry attributes; the scanner's own failures are a bare
// message, which is why this asks the error what it is rather than reading a
// field off it.
func issueParts(err error) (msg string, attrs []string) {
	var c capturedLog
	if errors.As(err, &c) {
		return c.Msg, c.Attrs
	}
	return err.Error(), nil
}

// issueLines renders every captured issue and records the line each one starts
// on. Entries wrap rather than truncate — the status line is the one-line
// summary — so the cursor addresses issues while the window scrolls by lines.
func (m Model) issueLines() (lines []string, starts []int) {
	for i, e := range m.scanErrs {
		starts = append(starts, len(lines))
		msg, attrs := issueParts(e)
		lines = append(lines, m.theme.IssueEntry(i+1, msg, attrs, i == m.issueCursor, m.width)...)
	}
	return lines, starts
}

// issueOffsets reports the line each issue starts on and the pane's total
// height, wrapping the entries but styling nothing. The scroll sync only ever
// needed these counts, and taking them from issueLines rendered every issue a
// second time on each keypress.
func (m Model) issueOffsets() (starts []int, total int) {
	for i, e := range m.scanErrs {
		starts = append(starts, total)
		msg, attrs := issueParts(e)
		msgLines, attrLines := issuePlainLines(i+1, msg, attrs, m.width)
		total += len(msgLines) + len(attrLines)
	}
	return starts, total
}

func (m Model) issuesView() string {
	if len(m.scanErrs) == 0 {
		return m.theme.Empty("No issues were logged during the scan", m.width)
	}

	lines, _ := m.issueLines()
	h := m.listHeight()
	offset := max(min(m.issueOffset, len(lines)-h), 0)
	return strings.Join(lines[offset:min(offset+h, len(lines))], "\n")
}

func (m Model) emptyText() string {
	// Named before the filter is blamed: a file holding nothing but floating tags
	// looks empty, and the tabs are not what changes that.
	if n := m.hiddenFloatingCount(); n > 0 && len(m.visible) == 0 {
		return fmt.Sprintf("%d floating tag(s) hidden, nothing else to report (p lists them)", n)
	}
	if len(m.rows) == 0 {
		if m.phase == phaseScanning {
			return "scanning…"
		}
		if len(m.scanErrs) > 0 && m.checked > 0 && len(m.scanErrs) >= m.checked {
			return fmt.Sprintf("No file could be checked — %d error(s)", len(m.scanErrs))
		}
		return "Everything is up to date"
	}
	return fmt.Sprintf("No %s updates with strategy %s (1 shows all, s changes the strategy)",
		m.filter.Label(), headerStrategyName(m.target))
}
