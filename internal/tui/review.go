package tui

import (
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

// The review sheet sits between `a` and the first write: every ticked change is
// listed as the line it replaces and the line it writes, grouped by file, so a
// major bump can never be written without having been seen.

// handleReviewKey reads the sheet's keys: move, untick, write, back.
func (m Model) handleReviewKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	rows := m.selectedRows()
	switch {
	case key.Matches(msg, m.keys.Quit) && msg.String() == "ctrl+c":
		return m, m.quit()
	case msg.String() == "esc", msg.String() == "q":
		m.phase = phaseBrowsing
		return m, nil
	case msg.String() == "enter":
		return m.confirmReview()
	case key.Matches(msg, m.keys.Up):
		m.reviewCursor = max(m.reviewCursor-1, 0)
	case key.Matches(msg, m.keys.Down):
		m.reviewCursor = min(m.reviewCursor+1, max(len(rows)-1, 0))
	case key.Matches(msg, m.keys.Toggle):
		if m.reviewCursor < len(rows) {
			if r := m.rowByKey(rowKey(rows[m.reviewCursor])); r != nil {
				r.Selected = false
			}
		}
		if len(m.selectedRows()) == 0 {
			m.phase = phaseBrowsing
			m.setStatus(StatusInfo, "nothing ticked any more")
			return m, nil
		}
		m.reviewCursor = min(m.reviewCursor, len(m.selectedRows())-1)
	}
	return m, nil
}
