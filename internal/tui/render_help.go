package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// helpGutter is the blank space between the two halves of the help dialog.
const helpGutter = 4

// helpKeyGap separates a key from what it does.
const helpKeyGap = 2

// helpCell draws one entry: the key in the accent, padded to its column, then
// the description, dimmed like every other piece of chrome.
func (t Theme) helpCell(e HelpEntry, keyW int) string {
	return t.accent().Render(padRight(e.Keys, keyW)) + strings.Repeat(" ", helpKeyGap) + t.dim().Render(e.Desc)
}

// helpColumnWidths measures the entries at the given positions: the widest key
// and the widest whole cell.
func helpColumnWidths(entries []HelpEntry, from, step int) (keyW, cellW int) {
	descW := 0
	for i := from; i < len(entries); i += step {
		keyW = max(keyW, lipgloss.Width(entries[i].Keys))
		descW = max(descW, lipgloss.Width(entries[i].Desc))
	}
	return keyW, keyW + helpKeyGap + descW
}

// HelpPanel lays the entries out for the `?` dialog: two to a line, read left
// to right, with the jump line under them. A terminal too narrow for two
// columns gets one, in the same order. No headings — the set is small enough
// to be read whole.
func (t Theme) HelpPanel(entries []HelpEntry, jump HelpEntry, width int) []string {
	lk, lw := helpColumnWidths(entries, 0, 2)
	rk, rw := helpColumnWidths(entries, 1, 2)

	var out []string
	if lw+helpGutter+rw <= width {
		for i := 0; i < len(entries); i += 2 {
			line := padDisplay(t.helpCell(entries[i], lk), lw)
			if i+1 < len(entries) {
				line += strings.Repeat(" ", helpGutter) + t.helpCell(entries[i+1], rk)
			}
			out = append(out, line)
		}
	} else {
		k, _ := helpColumnWidths(entries, 0, 1)
		for _, e := range entries {
			out = append(out, fit(t.helpCell(e, k), width))
		}
	}

	if jump.Keys != "" {
		out = append(out, fit(t.dim().Render(jump.Keys+strings.Repeat(" ", helpKeyGap)+jump.Desc), width))
	}
	return out
}
