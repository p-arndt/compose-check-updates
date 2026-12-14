package tui

import (
	"fmt"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

func (m Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.phase != phaseScanning && m.phase != phaseBrowsing {
		return m, nil
	}
	delta := 0
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		delta = -1
	case tea.MouseButtonWheelDown:
		delta = 1
	}
	if delta == 0 {
		return m, nil
	}
	m.touched = true
	// The wheel scrolls whichever pane is on screen.
	if m.showNotes {
		m.notesOffset += delta
		m.clampNotesOffset()
	} else if m.showIssues {
		m.moveIssueCursor(delta)
	} else {
		m.moveCursor(delta)
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.touched = true
	if m.phase == phaseRestartPrompt {
		return m.handleRestartKey(msg)
	}
	if m.phase == phaseReview {
		return m.handleReviewKey(msg)
	}

	// The help dialog covers the pane, so keys acting on hidden rows are inert and
	// esc closes the dialog rather than quitting behind it.
	if m.showHelp {
		if key.Matches(msg, m.keys.Help) || key.Matches(msg, m.keys.Back) || key.Matches(msg, m.keys.Quit) {
			m.showHelp = false
		}
		return m, nil
	}

	// The issues pane owns the keyboard while it is open, which is also what
	// lets esc mean "back to the list" there and "quit" everywhere else.
	if m.showIssues {
		return m.handleIssuesKey(msg)
	}

	// The notes pane likewise, and for the same reason: its j/k scroll text,
	// not the list hidden behind it.
	if m.showNotes {
		return m.handleNotesKey(msg)
	}

	// The detail column claims only the keys it needs and hands the rest back
	// to the list.
	if m.focus == focusSide {
		if handled, model, cmd := m.handleSideKey(msg); handled {
			return model, cmd
		}
	}

	if key.Matches(msg, m.keys.Quit) {
		return m, m.quit()
	}

	// Applying is short and touches files; ignore everything but quit so the
	// list cannot be re-sorted out from under the results arriving for it.
	if m.phase != phaseScanning && m.phase != phaseBrowsing {
		return m, nil
	}

	return m.handleListKey(msg)
}

// handleListKey reads the keys of the list itself: every pane that could have
// claimed the key has already declined it by the time handleKey gets here.
func (m Model) handleListKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Up):
		m.moveCursor(-1)
	case key.Matches(msg, m.keys.Down):
		m.moveCursor(1)
	case key.Matches(msg, m.keys.PageUp):
		m.pageCursor(-1)
	case key.Matches(msg, m.keys.PageDown):
		m.pageCursor(1)
	case key.Matches(msg, m.keys.Home):
		m.moveCursor(-len(m.entries))
	case key.Matches(msg, m.keys.End):
		m.moveCursor(len(m.entries))
	case key.Matches(msg, m.keys.Toggle):
		m.toggleCurrent()
	case key.Matches(msg, m.keys.Details):
		// A row opens its details; a header has none, so enter folds it.
		if m.currentRow() != nil {
			if m.sidebarAvailable() {
				m.focus = focusSide
			}
			break
		}
		m.toggleGroup(m.cursorGroup())
	case key.Matches(msg, m.keys.FilterTab):
		m.setFilter(Filter(int(msg.String()[0] - '1')))
	case key.Matches(msg, m.keys.FilterNext):
		m.setFilter(stepFilter(m.filter, 1))
	case key.Matches(msg, m.keys.FilterPrev):
		m.setFilter(stepFilter(m.filter, -1))
	case key.Matches(msg, m.keys.Left):
		// On a row ← picks the next smaller bump; on a header it folds.
		if m.currentRow() != nil {
			m.cycleRowTarget(-1)
			break
		}
		m.collapseGroup()
	case key.Matches(msg, m.keys.Right):
		if m.currentRow() != nil {
			m.cycleRowTarget(1)
			break
		}
		m.expandOrChild()
	case key.Matches(msg, m.keys.Target):
		m.cycleTarget()
	case key.Matches(msg, m.keys.Floating):
		cmd := m.toggleFloating()
		return m, cmd
	case key.Matches(msg, m.keys.Issues):
		m.openIssues()
	case key.Matches(msg, m.keys.Notes):
		cmd := m.openNotes()
		return m, cmd
	case key.Matches(msg, m.keys.Help):
		m.toggleHelp()
	case key.Matches(msg, m.keys.Apply):
		return m.handleApply()
	}
	return m, nil
}

// setFileSelected is space on a file header: tick or clear every row of that
// file. Collapse-blind, since folding is display only, and asymmetric about the
// filter: ticking only adds rows the filter shows, while clearing sweeps the
// whole file — so it can never leave a ticked row that no header reports.
func (m *Model) setFileSelected(node int, v bool) {
	if node < 0 || node >= len(m.nodes) {
		return
	}
	verb := "unticked"
	idxs := m.fileRowsUnfiltered(node)
	if v {
		verb = "ticked"
		idxs = m.nodeRows(node)
	}

	n := 0
	for _, ri := range idxs {
		r := &m.rows[ri]
		// Only actionable rows can be ticked, but anything already ticked can be
		// cleared, or a row that lost its target would stay stuck on.
		if (v && !r.Actionable()) || r.Selected == v {
			continue
		}
		r.Selected = v
		n++
	}
	m.setStatus(StatusInfo, fmt.Sprintf("%s %s in %s", verb, pluralise(n, "update", "updates"), m.relLabel(m.nodes[node].label)))
}

// fileRowsUnfiltered is nodeRows without the filter, so clearing a file really
// clears it.
func (m Model) fileRowsUnfiltered(node int) []int {
	idxs := make([]int, 0, len(m.rows))
	for i, r := range m.rows {
		if m.fileNode(r.FilePath()) == node {
			idxs = append(idxs, i)
		}
	}
	return idxs
}

// quit is the one way the program ends on a keypress: the scan is cancelled so
// its goroutines do not outlive the screen they were drawing into.
func (m *Model) quit() tea.Cmd {
	m.cancel()
	m.phase = phaseDone
	return tea.Quit
}

// handleIssuesKey drives the issues pane. It reads only navigation, the two
// ways out, and quit: every list key would act on a list nobody can see.
func (m Model) handleIssuesKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Back), key.Matches(msg, m.keys.Issues):
		m.showIssues = false
		m.syncScroll()
	case key.Matches(msg, m.keys.Quit):
		return m, m.quit()
	case key.Matches(msg, m.keys.Up):
		m.moveIssueCursor(-1)
	case key.Matches(msg, m.keys.Down):
		m.moveIssueCursor(1)
	case key.Matches(msg, m.keys.PageUp):
		m.moveIssueCursor(-m.listHeight())
	case key.Matches(msg, m.keys.PageDown):
		m.moveIssueCursor(m.listHeight())
	case key.Matches(msg, m.keys.Home):
		m.moveIssueCursor(-len(m.scanErrs))
	case key.Matches(msg, m.keys.End):
		m.moveIssueCursor(len(m.scanErrs))
	case key.Matches(msg, m.keys.Help):
		m.showHelp = !m.showHelp
		m.syncIssueScroll()
	}
	return m, nil
}

func (m Model) handleRestartKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Yes):
		m.restartTargets = m.affectedFiles()
		m.phase = phaseRestarting
		// Quitting here hands control back to Run, which runs docker after the
		// alt screen is torn down.
		return m, tea.Quit
	case key.Matches(msg, m.keys.No):
		// Back to the list rather than out: a declined restart is often "not yet",
		// with more updates still to pick. The written rows stay RowApplied, so a
		// later y restarts their stacks along with the new ones.
		m.phase = phaseBrowsing
		m.setStatus(StatusInfo, "updates written, nothing restarted")
		return m, nil
	case key.Matches(msg, m.keys.Quit):
		m.phase = phaseDone
		return m, tea.Quit
	}
	return m, nil
}

// handleSideKey reads the keys the detail column claims while it has the focus:
// ↑↓ between the fields, ←→ to change the focused one, esc back to the list.
// space and enter are swallowed — ticking a row or re-opening the column from
// inside it would be a surprise. Every other key falls through to the list, so
// the column never becomes a mode: a, s, ? and q keep working from it.
func (m Model) handleSideKey(msg tea.KeyMsg) (bool, tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Back):
		m.focus = focusList
		return true, m, nil
	case key.Matches(msg, m.keys.Left):
		return true, m, m.cycleSideValue(-1)
	case key.Matches(msg, m.keys.Right):
		return true, m, m.cycleSideValue(1)
	case key.Matches(msg, m.keys.Up):
		m.sideField = m.stepField(-1)
		return true, m, nil
	case key.Matches(msg, m.keys.Down):
		m.sideField = m.stepField(1)
		return true, m, nil
	case key.Matches(msg, m.keys.Toggle), key.Matches(msg, m.keys.Details):
		return true, m, nil
	}
	return false, m, nil
}

// stepField moves the sidebar cursor by delta, skipping fields that are not on
// screen — the scope has nothing to answer until a cap exists.
func (m Model) stepField(delta int) sideField {
	f := int(m.sideField)
	for range sideFieldCount {
		f = stepIndex(int(sideFieldCount), f, delta)
		if m.fieldVisible(sideField(f)) {
			return sideField(f)
		}
	}
	return fieldTarget
}

// fieldVisible reports whether the sidebar currently draws this field.
func (m Model) fieldVisible(f sideField) bool {
	switch f {
	case fieldScope:
		// The scope has nothing to answer until a cap exists.
		r := m.currentRow()
		return r != nil && r.Pin != ""
	case fieldVersioning:
		// Only where reading the tags is the thing that failed. Every other row is
		// proof that the scheme it is being read under works, and a field offering
		// to change it would be an invitation to break a row that is fine.
		r := m.currentRow()
		return r != nil && r.Update.IsUnreadable()
	}
	return true
}
