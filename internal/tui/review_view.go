package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/p-arndt/compose-check-updates/internal/policy"
)

// reviewView renders the review sheet into exactly height lines of at most
// width columns. The changes are m.selectedRows(), grouped by compose file in
// order of first appearance; the one at m.reviewCursor is highlighted, and the
// body scrolls so that change stays on screen.
func (m Model) reviewView(width, height int) string {
	if height <= 0 {
		return ""
	}
	t := m.theme
	width = clampWidth(width)

	if height < boxChrome/2+1 { // too short for a frame: plain lines only
		lines := make([]string, height)
		for i := range lines {
			lines[i] = ""
		}
		lines[0] = fit(t.accent().Render("review"), width)
		return strings.Join(lines, "\n")
	}

	innerW := width - boxChrome
	innerH := height - 2
	changes := m.selectedRows()
	cursor := min(max(m.reviewCursor, 0), max(len(changes)-1, 0))

	// Body: one block per change, groups separated by a blank line. Track where
	// the cursor change starts and ends so the scroll can keep all of it visible.
	var body []string
	curStart, curEnd := 0, 0
	files := map[string]bool{}
	var lastFile string
	groupCount := 0
	for _, r := range changes {
		files[r.Update.FilePath] = true
	}

	if len(changes) == 0 {
		body = append(body, t.dim().Render("no changes ticked"))
	}
	for i, r := range changes {
		if r.Update.FilePath != lastFile {
			if groupCount > 0 {
				body = append(body, "")
			}
			groupCount++
			lastFile = r.Update.FilePath
			n := 0
			for _, c := range changes {
				if c.Update.FilePath == lastFile {
					n++
				}
			}
			noun := "changes"
			if n == 1 {
				noun = "change"
			}
			body = append(body, lipgloss.NewStyle().Bold(true).Foreground(t.Text).Render("▾ "+lastFile)+
				"  "+t.dim().Render(fmt.Sprintf("%d %s", n, noun)))
		}

		block := m.reviewBlock(r, innerW, i == cursor)
		if i == cursor {
			curStart = len(body)
			curEnd = len(body) + len(block) - 1
		}
		body = append(body, block...)
	}

	title := t.accent().Render("review") + " " + t.dim().Render(fmt.Sprintf("· %d changes · %d %s", len(changes), len(files), plural(len(files), "file", "files")))
	footer := t.dim().Render("a .ccu backup is written next to every file before it changes")

	var top, bottom []string
	if innerH >= 3 {
		top = []string{title}
		bottom = []string{footer}
	}
	if innerH >= 8 {
		top = append(top, "")
		bottom = append([]string{""}, bottom...)
	}
	avail := innerH - len(top) - len(bottom)
	if avail < 1 {
		avail = max(innerH, 1)
	}

	// Scroll: start from the top, and move the window only as far as needed to
	// bring the cursor change into view.
	offset := 0
	if curEnd >= avail {
		offset = curEnd - avail + 1
	}
	if curStart < offset {
		offset = curStart
	}
	offset = max(0, min(offset, len(body)-avail))

	inner := make([]string, 0, innerH)
	inner = append(inner, top...)
	for i := 0; i < avail; i++ {
		line := ""
		if offset+i < len(body) {
			line = body[offset+i]
		}
		inner = append(inner, line)
	}
	inner = append(inner, bottom...)
	if len(inner) > innerH {
		inner = inner[:innerH]
	}

	return strings.Join(t.Box(inner, innerW, innerH, false), "\n")
}

// reviewBlock renders one change: the service line, the old and new image line,
// and a note for majors. The first line carries the cursor highlight when hl is
// set; every segment on it is given the highlight background so the colours
// do not reset it partway along the row.
func (m Model) reviewBlock(r Row, innerW int, hl bool) []string {
	t := m.theme
	u := r.Update

	bg := lipgloss.Color("")
	if hl {
		bg = t.Highlight
	}
	seg := func(st lipgloss.Style, s string) string {
		if hl {
			st = st.Background(bg)
		}
		return st.Render(s)
	}

	service := strings.Join(u.Services, ", ")
	if service == "" {
		service = u.ImageName
	}
	service = padRight(truncatePlain(service, 18), 18)

	level := strings.ToLower(r.Level.String())
	levelSeg := seg(lipgloss.NewStyle().Foreground(t.LevelColor(r.Level)), level)
	if r.Level == policy.LevelMajor {
		levelSeg = seg(lipgloss.NewStyle().Foreground(t.Major).Bold(true), "MAJOR")
	}

	head := seg(lipgloss.NewStyle(), "  ") +
		seg(lipgloss.NewStyle().Foreground(t.Accent), "● ") +
		seg(lipgloss.NewStyle().Foreground(t.Text), service) +
		seg(lipgloss.NewStyle(), "  ") +
		levelSeg
	if hl {
		// Pad the rest of the line with the highlight background.
		if n := innerW - lipgloss.Width(head); n > 0 {
			head += seg(lipgloss.NewStyle(), strings.Repeat(" ", n))
		}
	}

	oldLine := strings.TrimSpace(u.RawLine)
	newLine := oldLine
	switch {
	case u.LatestTag != "" && u.CurrentTag != "":
		newLine = strings.Replace(oldLine, u.CurrentTag, u.LatestTag, 1)
	case u.LatestTag == "" && u.LatestDigest != "":
		newLine = oldLine + "@" + shortDigest(u.LatestDigest)
	}

	lines := []string{
		head,
		lipgloss.NewStyle().Foreground(t.Major).Render("      - " + oldLine),
		lipgloss.NewStyle().Foreground(t.Patch).Render("      + " + newLine),
	}
	if r.Level == policy.LevelMajor {
		lines = append(lines, "      "+lipgloss.NewStyle().Foreground(t.Warn).Render("! major: read the release notes first"))
	}
	return lines
}

// plural picks the singular or plural noun for n.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
