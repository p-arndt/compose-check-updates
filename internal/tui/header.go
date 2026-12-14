package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// headerTabOrder is the order the filter tabs are drawn in, matching the number
// keys 1-5.
var headerTabOrder = []Filter{FilterAll, FilterMajor, FilterMinor, FilterPatch, FilterDigest}

// headerTabGap separates two filter tabs.
const headerTabGap = "   "

// headerLines is the fixed block above the pane. It must return exactly
// topChrome lines: listHeight is derived from that number, and one line more or
// less scrolls the alt screen on every keypress.
//
//	 ccu  ~/stacks · 4 files                                strategy: latest (s)
//	  1 All 11   2 Major 3   3 Minor 3   4 Patch 4   5 Digest 1    tab ⇥ switch
//	────━━━━━━────────────────────────────────────────────────────────────────
//	(blank)
func (m Model) headerLines() []string {
	w := clampWidth(m.width)
	dim := m.theme.dim()
	accent := m.theme.accent()

	title := accent.Render(" ccu") +
		dim.Render("  "+headerRootLabel(m.opts.Root)+" · "+pluralise(m.total, "file", "files"))
	// Each of the two settings names its key where it is shown, so neither
	// needs the help dialog to be found.
	strategy := dim.Render("strategy: ") + accent.Render(headerStrategyName(m.target)) +
		dim.Render(" ("+m.keys.Target.Help().Key+")")
	line1 := headerJoinLR(title, strategy, w)

	tabs, activeFrom, activeTo := m.headerTabs()
	line2 := fit("  "+tabs, w)
	// The hint gives way to the tabs: it is only drawn where both fit.
	if hint := m.keys.FilterNext.Help().Key + " ⇥ switch"; 2+lipgloss.Width(tabs)+2+lipgloss.Width(hint) <= w {
		line2 = headerJoinLR("  "+tabs, dim.Render(hint), w)
	}

	rule := dim.Render(strings.Repeat("─", max(activeFrom, 0))) +
		accent.Render(strings.Repeat("━", max(activeTo-activeFrom, 0))) +
		dim.Render(strings.Repeat("─", max(w-activeTo, 0)))
	line3 := fit(rule, w)

	return []string{line1, line2, line3, ""}
}

// footerLines is the chrome pinned to the last rows. It must return exactly
// bottomHeight() lines: a rule, then the state on the left and the key hints on
// the right.
func (m Model) footerLines() []string {
	w := clampWidth(m.width)
	rule := m.theme.dim().Render(strings.Repeat("─", w))

	state := m.footerState()
	if n := len(m.scanErrs); n > 0 {
		state += m.theme.dim().Render(" · ") +
			lipgloss.NewStyle().Foreground(m.theme.Warn).Render(fmt.Sprintf("! %s (i)", pluralise(n, "issue", "issues")))
	}

	hints := m.headerHints(w, lipgloss.Width(state))
	return []string{rule, headerJoinLR(state, hints, w)}
}

// headerTabs renders the filter tabs with their counts and reports the columns
// the active tab's label occupies, so the marker rule can sit under it.
func (m Model) headerTabs() (line string, activeFrom, activeTo int) {
	var b strings.Builder
	col := 2 // the two-space indent in front of the tabs
	for i, f := range headerTabOrder {
		if i > 0 {
			b.WriteString(headerTabGap)
			col += len(headerTabGap)
		}
		// The digit that jumps to the tab sits in front of it, dimmed; the marker
		// rule goes under the label alone.
		digit := fmt.Sprintf("%d ", i+1)
		b.WriteString(m.theme.dim().Render(digit))
		col += len(digit)

		label := fmt.Sprintf("%s %d", headerFilterName(f), m.headerTabCount(f))
		width := lipgloss.Width(label)
		if f == m.filter {
			b.WriteString(lipgloss.NewStyle().Foreground(m.theme.Text).Bold(true).Render(label))
			activeFrom, activeTo = col, col+width
		} else {
			b.WriteString(m.theme.dim().Render(label))
		}
		col += width
	}
	return b.String(), activeFrom, activeTo
}

// headerTabCount is how many rows a tab would show. All counts what the list is
// about at all; the others count the rows of that level, mirroring rowVisible.
func (m Model) headerTabCount(f Filter) int {
	if f == FilterAll {
		return m.eligibleCount()
	}
	n := 0
	for _, r := range m.rows {
		if m.rowEligible(r) && f.Matches(r.Level) {
			n++
		}
	}
	return n
}

// footerState is the left half of the footer: what the program is doing, or
// what the user has ticked, without the issue count.
func (m Model) footerState() string {
	dim := m.theme.dim()
	switch m.phase {
	case phaseScanning:
		return m.spinner.View() + dim.Render(fmt.Sprintf(" checked %d/%d files · %s",
			m.checked, m.total, pluralise(len(m.rows), "update", "updates")))
	case phaseApplying:
		return m.status(StatusInfo, fmt.Sprintf("applying… %d remaining", m.applyActive+len(m.applyQueue)))
	case phaseRestartPrompt:
		return m.status(StatusWarn, fmt.Sprintf("restart %d compose file(s) with docker compose up -d? (y/n)",
			len(m.affectedFiles())))
	}
	if m.statusText != "" {
		return m.status(m.statusKind, m.statusText)
	}
	return dim.Render(fmt.Sprintf("%d of %d ticked · %s",
		m.selectedCount(), m.eligibleCount(), pluralise(m.total, "file", "files")))
}

// headerHints renders the key hints for whatever has the keyboard, giving them
// up one at a time — in the order hintSet names — until they fit beside a left
// half of leftW columns in width w. The state is what the hints give way to:
// it keeps up to two thirds of the width, so a scan in progress can still name
// its issues on an 80-column terminal.
func (m Model) headerHints(w, leftW int) string {
	bindings, drop := m.hintSet()

	budget := w - min(leftW, 2*w/3) - 2
	keyStyle, descStyle := m.theme.accent(), m.theme.dim()
	dropped := make([]bool, len(bindings))
	render := func() string {
		var parts []string
		for i, b := range bindings {
			if h := b.Help(); !dropped[i] && h.Key != "" {
				parts = append(parts, keyStyle.Render(h.Key)+descStyle.Render(" "+h.Desc))
			}
		}
		return strings.Join(parts, descStyle.Render("  "))
	}

	for next := 0; ; next++ {
		if s := render(); lipgloss.Width(s) <= budget {
			return s
		}
		if next >= len(drop) {
			return ""
		}
		dropped[drop[next]] = true
	}
}

// headerJoinLR puts left and right on one line of width w, with right flush to
// the edge. The left side is cut first if the two cannot both fit.
func headerJoinLR(left, right string, w int) string {
	w = clampWidth(w)
	rw := lipgloss.Width(right)
	if rw == 0 {
		return fit(left, w)
	}
	if rw > w-2 {
		return fit(left, w)
	}
	left = lipgloss.NewStyle().MaxWidth(max(w-rw-1, 0)).Render(left)
	gap := max(w-lipgloss.Width(left)-rw, 1)
	return left + strings.Repeat(" ", gap) + right
}

// headerStrategyName is the word the user sees for a target. The level names
// are what the scanner calls them; the header speaks in terms of the strategy.
func headerStrategyName(t Target) string {
	switch t {
	case TargetPatch:
		return "safe"
	case TargetMinor:
		return "minor"
	default:
		return "latest"
	}
}

// headerFilterName is the capitalised tab label for a filter.
func headerFilterName(f Filter) string {
	label := f.Label()
	return strings.ToUpper(label[:1]) + label[1:]
}

// headerRootLabel is the scan root with the home directory shortened to ~.
func headerRootLabel(root string) string {
	if root == "" || root == "." {
		if wd, err := os.Getwd(); err == nil {
			root = wd
		} else {
			return "."
		}
	}
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(root, home) {
		return "~" + root[len(home):]
	}
	return root
}

// pluralise is "1 file" or "3 files".
func pluralise(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}
