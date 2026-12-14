package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"

	"github.com/p-arndt/compose-check-updates/internal/policy"
)

// truncateLeft drops leading runes, keeping the informative end of a path.
func truncateLeft(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= w {
		return s
	}
	if w == 1 {
		return "…"
	}
	r := []rune(s)
	return "…" + string(r[len(r)-(w-1):])
}

// Row columns, e.g.
//
//	● web           nginx             1.25.3 → 1.27.2           minor   ‹+2› cap minor
//
// The fixed columns are budgeted first. The image name absorbs what is left
// before the version delta is touched, so a long registry reference truncates
// instead of pushing the list out of alignment.
const (
	rowSvcW     = 14 // service names, comma-joined when several share the image
	rowSvcNarrW = 10 // narrow terminals: keep some room for the image
	rowImgW     = 18
	rowMinImgW  = 6
	rowLevelW   = 6             // fits "digest", the longest level word
	rowBadgeW   = rowLevelW + 2 // the level chip: a space each side of the word
	rowDeltaW   = 20            // a typical "v2.11.14 → v3.1.7"; longer deltas shrink
	rowTextW    = 40            // unreadable / no-target / error texts may be wider
	// rowRoomyW is the width from which columns are set two spaces apart. One
	// space is all a narrow list can afford; two is what lets the eye run down
	// a column instead of along a row.
	rowRoomyW = 70
	// Widest trailer, "‹+2› cap minor". Budgeted for every row (see RowLine).
	rowTrailerW = 14
)

// rowCols are the column widths the list measured over its rows, so every
// column is as wide as its widest entry rather than a guess. Zero means "use
// the default".
type rowCols struct{ svc, img, delta int }

// RowLine renders one update as a single line no wider than width.
func (t Theme) RowLine(r Row, cursor bool, width int) string {
	return t.rowLine(r, cursor, width, rowCols{})
}

func (t Theme) rowLine(r Row, cursor bool, width int, cols rowCols) string {
	w := clampWidth(width)
	other := r.otherTargets()

	// Rows whose delta column carries a reason rather than a version delta.
	special := r.Update.IsUnreadable() || r.NoTarget || (r.State == RowFailed && r.Err != nil)

	mark, markStyle := t.rowMark(r)

	svcPlain := strings.Join(r.Update.Services, ",")
	if svcPlain == "" {
		svcPlain = r.Update.ImageName
	}
	svcW := rowSvcW
	if cols.svc > 0 {
		svcW = cols.svc
	}
	if w < 70 {
		svcW = min(svcW, rowSvcNarrW)
	}
	svcStyle := lipgloss.NewStyle().Foreground(t.Text)
	if r.Selected {
		// A ticked row has to read as ticked from across the screen, not only
		// by its one-column mark.
		svcStyle = svcStyle.Foreground(t.Accent).Bold(true)
	}
	if r.NoTarget {
		// Nothing to apply at the current target: the row reads as unavailable
		// rather than as an update the user forgot to tick.
		svcStyle = t.dim()
	}
	switch r.State {
	case RowApplied:
		svcStyle = t.dim().Strikethrough(true)
	case RowFailed:
		svcStyle = t.dim()
	}

	gap := " "
	if w >= rowRoomyW {
		gap = "  "
	}

	// Trailer: how many other versions exist, and the saved cap. The count is
	// left off special rows, where it would read as a second reason.
	var trailerParts []string
	if other > 0 && !special {
		trailerParts = append(trailerParts, t.dim().Render(fmt.Sprintf("‹+%d›", other)))
	}
	if r.Pin != "" {
		trailerParts = append(trailerParts, t.dim().Render("cap "+strings.ToLower(r.Pin.String())))
	}
	trailer := strings.Join(trailerParts, " ")
	trailerW := lipgloss.Width(trailer)

	// Mark and its space, service, gap, image, gap, delta, gap, level, gap,
	// trailer: everything that is not image or delta. The trailer is budgeted at
	// its widest, not its own width, so the image column does not jitter between
	// rows that have a count or cap and rows that do not.
	avail := w - (2 + rowBadgeW + 1 + svcW + 3*len(gap) + rowTrailerW)

	// The delta column has one width for every row, so the level column lines up.
	// Special rows get a wider column: their reason is text, not a version.
	deltaW := rowDeltaW
	if cols.delta > 0 {
		deltaW = cols.delta
	}
	if special {
		// The reason takes whatever the image column leaves, so the image stays
		// in line with the rows above it.
		deltaW = max(min(rowTextW, avail-min(imgWantFor(cols), avail/2)), 8)
	}
	if avail-deltaW < rowMinImgW {
		deltaW = max(avail-rowMinImgW, 1)
	}
	imgWant := rowImgW
	if cols.img > 0 {
		imgWant = cols.img
	}
	imgW := max(min(imgWant, avail-deltaW), 1)

	svc := svcStyle.Render(padRight(truncatePlain(svcPlain, svcW), svcW))
	image := t.dim().Render(padRight(truncatePlain(displayImage(r.Update.ImageName), imgW), imgW))

	var delta string
	switch {
	case r.State == RowFailed && r.Err != nil:
		delta = lipgloss.NewStyle().Foreground(t.Error).Render(truncatePlain(r.Err.Error(), deltaW))
	case r.Update.IsUnreadable():
		delta = lipgloss.NewStyle().Foreground(t.Unreadable).Render(truncatePlain(rowSpecialText(r), deltaW))
	case r.NoTarget:
		delta = t.dim().Italic(true).Render(truncatePlain(rowSpecialText(r), deltaW))
	default:
		delta = t.rowDeltaCell(r, deltaW)
	}
	deltaPad := max(deltaW-lipgloss.Width(delta), 0)

	// The level is a coloured chip at the front of the row, so the eye finds
	// every major before reading a single name. Rows with a reason instead of a
	// version keep the column blank.
	badge := strings.Repeat(" ", rowBadgeW)
	if !special {
		badge = t.levelChip(r.Level)
	}

	var b strings.Builder
	b.WriteString(markStyle.Render(mark))
	b.WriteByte(' ')
	b.WriteString(badge)
	b.WriteByte(' ')
	b.WriteString(svc)
	b.WriteString(gap)
	b.WriteString(image)
	b.WriteString(gap)
	b.WriteString(delta)
	if trailerW > 0 {
		b.WriteString(strings.Repeat(" ", deltaPad))
		b.WriteString(gap)
		b.WriteString(trailer)
	}

	return t.bar(fit(b.String(), w), w, cursor)
}

// rowMark is the one-column status glyph. Applied and failed outrank the rest:
// they are the outcome of an action the user already took.
func (t Theme) rowMark(r Row) (string, lipgloss.Style) {
	switch {
	case r.State == RowApplied:
		return "✓", lipgloss.NewStyle().Foreground(t.Success)
	case r.State == RowFailed:
		return "✗", lipgloss.NewStyle().Foreground(t.Error)
	case r.Update.IsUnreadable():
		return "!", lipgloss.NewStyle().Foreground(t.Unreadable)
	case r.NoTarget:
		return "·", t.dim()
	case r.Selected:
		return "✔", t.accent()
	default:
		return "○", t.dim()
	}
}

// rowSpecialText is the plain reason for rows with no version delta to show.
func rowSpecialText(r Row) string {
	if r.Update.IsUnreadable() {
		return "unreadable · " + r.Update.UnreadableReason
	}
	return "no " + targetLabel(r.Target) + " update"
}

// rowDeltaCell is the version delta shrunk to width. When even the trimmed form
// does not fit, only the destination is shown: that is where the row is going.
func (t Theme) rowDeltaCell(r Row, width int) string {
	current, latest := rowDelta(r)
	full := t.VersionDelta(current, latest, r.Level)
	if lipgloss.Width(full) <= width {
		return full
	}
	return lipgloss.NewStyle().
		Foreground(t.LevelColor(r.Level)).
		Render(truncatePlain(latest, width))
}

// bar paints a line as the cursor bar: padded to the full width, with the
// highlight background re-opened after every inner reset so it does not stop at
// the first coloured segment. Without a colour profile there is no background to
// paint, so the line is returned as it is.
func (t Theme) bar(s string, w int, on bool) string {
	if !on {
		return s
	}
	s = padDisplay(s, w)
	const reset = "\x1b[0m"
	open := strings.SplitN(t.highlight().Render("\x00"), "\x00", 2)[0]
	if open == "" {
		return s
	}
	return open + strings.ReplaceAll(s, reset, reset+open) + reset
}

// rowDelta is what the version column compares. A pin keeps its tag — that is
// what makes it a pin — so the digest it resolved to stands in for the new
// version; without it the column would read "latest → latest" and say nothing.
func rowDelta(r Row) (current, latest string) {
	if r.Level == policy.LevelPin && r.Update.LatestDigest != "" {
		return r.Update.CurrentTag, "@" + shortDigest(r.Update.LatestDigest)
	}
	return r.Update.CurrentTag, r.Update.LatestTag
}

// plainDelta is the unstyled form of VersionDelta, used for width budgeting.
func plainDelta(current, latest string) string {
	switch {
	case latest == "":
		return current
	case current == "":
		return latest
	default:
		return current + " → " + latest
	}
}

// measureCols sizes the list's columns to the rows it shows, capped so one
// long registry path cannot push everything else off the screen.
func measureCols(rows []Row, idx []int) rowCols {
	c := rowCols{svc: 6, img: 6, delta: 9}
	for _, i := range idx {
		r := rows[i]
		svc := strings.Join(r.Update.Services, ",")
		if svc == "" {
			svc = r.Update.ImageName
		}
		c.svc = max(c.svc, utf8.RuneCountInString(svc))
		c.img = max(c.img, utf8.RuneCountInString(displayImage(r.Update.ImageName)))
		if !r.Update.IsUnreadable() && !r.NoTarget {
			c.delta = max(c.delta, utf8.RuneCountInString(plainDelta(rowDelta(r))))
		}
	}
	c.svc = min(c.svc, 24)
	c.img = min(c.img, 40)
	c.delta = min(c.delta, 32)
	return c
}

func imgWantFor(cols rowCols) int {
	if cols.img > 0 {
		return cols.img
	}
	return rowImgW
}

// levelChip is the level as a fixed-width chip: dark text on the level colour,
// the same width for every level so the columns after it line up.
func (t Theme) levelChip(level policy.Level) string {
	label := badgeLabel(level)
	if label == "" {
		label = "-"
	}
	return lipgloss.NewStyle().
		Foreground(lipgloss.Color("235")).
		Background(t.LevelColor(level)).
		Bold(true).
		Render(" " + padRight(truncatePlain(label, rowLevelW), rowLevelW) + " ")
}
