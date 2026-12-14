package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
)

// GroupInfo is everything a file's header shows. Selected counts every row of
// the file, hidden ones included: collapsing or filtering must never make a
// pending selection invisible.
type GroupInfo struct {
	Path      string // the node key — the normalised file path, used for identity only
	Label     string // what the header prints: the path below the scan root
	Shown     int    // rows passing the current filter — what the group holds
	Total     int    // rows of the file regardless of the filter
	Selected  int
	Collapsed bool
	Cursor    bool
}

// groupInfo gathers the counts for one file's header.
func (m Model) groupInfo(nodeIdx int, cursor bool) GroupInfo {
	if nodeIdx < 0 || nodeIdx >= len(m.nodes) {
		return GroupInfo{Cursor: cursor}
	}
	n := m.nodes[nodeIdx]
	g := GroupInfo{
		Path:      n.key,
		Label:     m.relLabel(n.label),
		Collapsed: m.collapsed[n.key],
		Cursor:    cursor,
	}

	// From m.rows rather than nodeRows, which already honours the filter: Total
	// has to see the hidden rows so the header can say "2 of 7 updates".
	for _, r := range m.rows {
		if m.fileNode(r.FilePath()) != nodeIdx {
			continue
		}
		// Both counts go through the same predicates the list itself uses, so the
		// header cannot claim rows the filter — or the floating switch — removed.
		if !m.rowEligible(r) {
			continue
		}
		g.Total++
		if m.rowVisible(r) {
			g.Shown++
		}
		if r.Selected {
			g.Selected++
		}
	}
	return g
}

// groupRowIndent is how far a row sits in from its file header. Four columns,
// not two: the header has to read as the start of a block at a glance, and a
// row mark one step in from the fold arrow does not do that.
const groupRowIndent = 4

// groupRuleMin is the shortest rule worth drawing after a header's counts;
// with less room than that the header simply ends.
const groupRuleMin = 3

// GroupHeader renders one file as a section heading across the whole width:
//
//	▾ proxy/compose.yaml  2 updates · 1 ticked ─────────────────────────
//
// with ▸ when the group is folded. The rule is what sets a header apart from
// the rows under it even without colour; with colour the directory — the part
// that tells two compose.yaml files apart — carries the accent. The path is
// truncated from the left, because its tail identifies the file.
func (t Theme) GroupHeader(g GroupInfo, width int) string {
	w := clampWidth(width)

	arrow := "▾"
	if g.Collapsed {
		arrow = "▸"
	}

	count := groupCountText(g.Shown, g.Total)
	ticked := ""
	if g.Selected > 0 {
		ticked = fmt.Sprintf(" · %d ticked", g.Selected)
	}
	countW := utf8.RuneCountInString(count) + utf8.RuneCountInString(ticked)

	// Arrow and its gap, the label, two spaces, the counts. The label is what
	// gives way; the rule only takes what is left over.
	budget := max(w-2-2-countW, 4)
	label := truncateLeft(g.Label, budget)

	dir, base := "", label
	if i := strings.LastIndex(label, "/"); i >= 0 {
		dir, base = label[:i+1], label[i+1:]
	}
	name := t.accent().Render(base)
	if dir != "" {
		name = t.accent().Render(dir) + lipgloss.NewStyle().Foreground(t.Text).Bold(true).Render(base)
	}

	line := t.dim().Render(arrow) + " " + name + "  " + t.dim().Render(count)
	if ticked != "" {
		line += lipgloss.NewStyle().Foreground(t.Accent).Render(ticked)
	}
	if n := w - lipgloss.Width(line) - 1; n >= groupRuleMin {
		line += " " + t.rule().Render(strings.Repeat("─", n))
	}
	return t.bar(fit(line, w), w, g.Cursor)
}

// groupCountText spells out the update count, mentioning the filtered-away rows
// only when there are any — the common case reads "3 updates", not "3 of 3".
func groupCountText(shown, total int) string {
	if shown != total {
		return fmt.Sprintf("%d of %d updates", shown, total)
	}
	if total == 1 {
		return "1 update"
	}
	return fmt.Sprintf("%d updates", total)
}

// relLabel drops the scan root from a header path: the header line above the
// list already names it, and repeating it on every file is noise.
func (m Model) relLabel(label string) string {
	root := strings.Trim(strings.ReplaceAll(m.opts.Root, "\\", "/"), "/")
	if root == "" || root == "." {
		return label
	}
	if rest, ok := strings.CutPrefix(label, root+"/"); ok {
		return rest
	}
	return label
}
