package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/p-arndt/compose-check-updates/internal/policy"
)

func (m Model) handleApply() (tea.Model, tea.Cmd) {
	if len(m.selectedRows()) == 0 {
		m.setStatus(StatusWarn, "nothing ticked · press space on a row, then a")
		return m, nil
	}
	// Nothing is written yet: the review sheet shows every change first.
	m.phase = phaseReview
	m.reviewCursor = 0
	m.focus = focusList
	return m, nil
}

// confirmReview writes what the review sheet listed.
func (m Model) confirmReview() (tea.Model, tea.Cmd) {
	cmd := m.beginApply(m.selectedRows())
	if cmd == nil {
		m.phase = phaseBrowsing
		m.setStatus(StatusWarn, "nothing ticked any more")
		return m, nil
	}
	m.cancel() // a still-running scan would keep appending rows mid-apply
	return m, cmd
}

// toggleCurrent is space: on a row it flips the tick, on a header it ticks the
// whole file. A row with nothing at the current target has no tag to write and
// cannot be ticked. It never writes — that is what a and the review are for.
func (m *Model) toggleCurrent() {
	if e, ok := m.currentEntry(); ok && e.kind == entryHeader {
		// space on a header ticks everything under it, or clears it when all of
		// it is ticked already. Folding is enter / ←→.
		node := m.cursorNode()
		all := true
		for _, ri := range m.nodeRows(node) {
			if r := m.rows[ri]; r.Actionable() && !r.Selected {
				all = false
				break
			}
		}
		m.setFileSelected(node, !all)
		return
	}
	if r := m.currentRow(); r != nil && r.Actionable() {
		r.Selected = !r.Selected
	}
}

// setFilter switches to one of the filter tabs.
func (m *Model) setFilter(f Filter) {
	m.filter = f
	m.rebuild(m.cursorKey())
	m.syncScroll()
}

// cycleTarget steps the level every row is pointed at, and says so — a change
// this wide has to be announced or it reads as the list re-sorting itself.
func (m *Model) cycleTarget() { m.setTargetAnnounced(nextTarget(m.target)) }

// setTargetAnnounced is setTarget plus the status line, so every way in leaves
// the same trace.
func (m *Model) setTargetAnnounced(t Target) {
	m.setTarget(t)
	m.setStatus(StatusInfo, "strategy: "+headerStrategyName(t))
}

// Nothing to browse is a no-op with an explanation rather than an empty pane.
// toggleFloating lists or hides the floating-tag rows, fetching their digests
// the first time they are asked for — a run that was told not to pin must not
// spend those requests unasked. Returns nil when there is nothing to fetch.
func (m *Model) toggleFloating() tea.Cmd {
	m.showFloating = !m.showFloating

	// Hidden rows may not stay selected: `a` would then write a digest into a
	// line the user cannot see, and the apply count would name rows no header
	// reports.
	if !m.showFloating {
		for i := range m.rows {
			if m.rows[i].Level == policy.LevelPin {
				m.rows[i].Selected = false
			}
		}
	}

	m.rebuild(m.cursorKey())
	m.syncScroll()

	if m.showFloating && !m.floatingResolved {
		m.setStatus(StatusInfo, "resolving what the floating tags point at…")
		return m.startFloatingScan
	}

	m.setStatus(StatusInfo, m.floatingSummary())
	return nil
}

// floatingSummary is what the status line says about the switch, counting the
// rows rather than the images so it cannot disagree with the list.
func (m Model) floatingSummary() string {
	n := 0
	for _, r := range m.rows {
		if r.Level == policy.LevelPin {
			n++
		}
	}

	switch {
	case n == 0:
		return "no floating tags found"
	case m.showFloating:
		return fmt.Sprintf("%d floating tag(s) listed, applying one writes the digest it resolves to", n)
	default:
		return fmt.Sprintf("%d floating tag(s) hidden", n)
	}
}

// openIssues shows the pane listing every skipped image and unreadable file.
func (m *Model) openIssues() {
	if len(m.scanErrs) == 0 {
		m.setStatus(StatusInfo, "no issues were logged during the scan")
		return
	}
	m.showIssues = true
	m.issueCursor = 0
	m.issueOffset = 0
	m.syncIssueScroll()
}

// toggleHelp opens or closes the help dialog. The scroll sync keeps the list's
// window valid across the height the dialog takes from it.
func (m *Model) toggleHelp() {
	m.showHelp = !m.showHelp
	m.syncScroll()
}
