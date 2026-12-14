package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/p-arndt/compose-check-updates/internal/check"
	"github.com/p-arndt/compose-check-updates/internal/policy"
)

// The sidebar is where a single image is decided: which release it moves to, and
// whether that choice is remembered past this run. It follows the list rather
// than being opened, so which image is meant is never in question.

// sidebarMinTotal is the terminal width below which the two columns stop fitting
// side by side, leaving the list too cramped to read a path in.
const sidebarMinTotal = 96

// sidebarMinStacked is the width below which even a full-width panel has no room
// to say anything.
const sidebarMinStacked = 34

// sidebarPlacement is where the sidebar goes in the frame — never whether it
// exists: the cap and the per-image target have no keys of their own, so
// dropping it would put them out of reach. A narrow terminal stacks it below.
type sidebarPlacement int

const (
	sidebarNowhere sidebarPlacement = iota // no room for it at all
	sidebarStacked                         // a full-width panel below the list
	sidebarBeside                          // the right-hand column
)

// placeSidebar decides the layout for a terminal width.
func placeSidebar(total int) sidebarPlacement {
	switch {
	case total >= sidebarMinTotal:
		return sidebarBeside
	case clampWidth(total) >= sidebarMinStacked:
		return sidebarStacked
	default:
		return sidebarNowhere
	}
}

// sidebarPlacement is placeSidebar for the current frame.
func (m Model) sidebarPlacement() sidebarPlacement { return placeSidebar(m.width) }

// sidebarAvailable reports whether there is a sidebar for the focus to move into.
func (m Model) sidebarAvailable() bool { return m.sidebarPlacement() != sidebarNowhere }

// stackedSidebarHeight is how many rows the stacked panel takes off the list,
// its border included. Only the fields go in it: the path and the hint are
// already covered by the list and the footer.
func (m Model) stackedSidebarHeight() int {
	if m.sidebarPlacement() != sidebarStacked {
		return 0
	}
	return m.stackedSidebarFields() + 2
}

// stackedSidebarFields is the number of lines inside that panel: the image and
// its candidates, the cap, and the versioning scheme on a row that could not be
// read. The scope rides on the cap line, so it costs no line of its own.
func (m Model) stackedSidebarFields() int {
	if m.currentRow() == nil {
		return 1
	}

	n := 3
	if m.fieldVisible(fieldVersioning) {
		n++
	}
	return n
}

// stackedSidebar renders the panel that goes below the list.
func (m Model) stackedSidebar() []string {
	inner := max(clampWidth(m.width)-boxChrome, 1)
	fields := m.stackedSidebarFields()
	return m.theme.Box(m.sidebarLines(inner, fields), inner, fields, m.focus == focusSide)
}

// sidebarWidth is how much of the frame the right column takes. Wide enough for
// a tag and its label, and capped so a very wide terminal spends the extra room
// on the list, where long paths live.
func sidebarWidth(total int) int {
	if total < sidebarMinTotal {
		return 0
	}
	return min(max(total/3, 40), 60)
}

// sideField is one of the questions the sidebar asks. The order is the order
// they are rendered and cycled in.
type sideField int

const (
	fieldTarget     sideField = iota // the release this run would apply
	fieldVersioning                  // how this image's tags are read, on the rows where reading them failed
	fieldCap                         // the ceiling to remember, as a level of its own
	fieldScope                       // which config file remembers it
	sideFieldCount
)

// focusArea is which half of the frame the keyboard is talking to. The list keeps
// it until deliberately handed over, so every reflex key keeps its meaning.
type focusArea int

const (
	focusList focusArea = iota

	focusSide
)

// capChoicesFor are the values the cap field steps through for one image. The cap
// names a level of its own: the target is what this run does, the cap is what
// every future run may not exceed, so levels the image has no release for are
// still offered. Major is the exception — it appears only when a global cap
// exists, where it is how a project waives that ceiling.
func (m Model) capChoicesFor(image string) []policy.Level {
	choices := []policy.Level{"", policy.LevelPatch, policy.LevelMinor}
	if m.capInScope(pinGlobal, image) != "" {
		choices = append(choices, policy.LevelMajor)
	}
	return choices
}

// scopeChoices are the files a cap can be remembered in, in the order the field
// steps through them.
var scopeChoices = []pinScope{pinProject, pinGlobal}

// versioningChoices are the values the versioning field steps through. The empty
// one comes first because it is where every image starts: it is not a third
// scheme but the absence of a preference, i.e. the run's default.
var versioningChoices = []policy.Versioning{"", policy.VersioningSemver, policy.VersioningLoose}

// sidebarLines renders the right column for the row under the cursor, within the
// height it is given. Read first, edit second: the image and its versions come
// before the fields, and the notes and the key hint go last, so a short panel
// drops those before it drops anything the user can change.
func (m Model) sidebarLines(width, height int) []string {
	r := m.currentRow()
	if r == nil {
		return m.fileSummaryLines(width, height)
	}
	if m.sidebarPlacement() == sidebarStacked {
		return m.stackedLines(r, width, height)
	}

	dim := m.theme.dim()
	u := r.Update

	name := u.ImageName
	if len(u.Services) > 0 {
		name = strings.Join(u.Services, ", ")
	}
	file := "file   " + shortPath(u.FilePath)
	if u.ComposePath != "" {
		file += "  via Dockerfile"
	}

	title := m.theme.sideTitle(name, width)
	image := dim.Render(fit("image  "+displayImage(u.ImageName)+":"+u.CurrentTag, width))
	fileLine := dim.Render(fit(file, width))
	versions := m.versionLines(r, width)
	fields := m.fieldLines(r, width)

	// Context gives way before the fields: first the versions block, then the
	// file and image lines. The title and the editable fields stay.
	limit := max(height, 1)
	var out []string
	for _, layout := range [][][]string{
		{{title, image, fileLine, ""}, versions, {""}, fields},
		{{title, image, fileLine, ""}, fields},
		{{title, image}, fields},
		{{title}, fields},
	} {
		out = out[:0]
		for _, part := range layout {
			out = append(out, part...)
		}
		if len(out) <= limit {
			break
		}
	}

	// The tail is optional, so it is offered whole, then reduced to the hint, then
	// dropped, in that order, to fit what the panel has left.
	var notes []string
	if summary := m.notesSummary(r); summary != "" {
		notes = append(notes, dim.Render(fit(summary, width)))
	}
	if link := m.sidebarLink(r); link != "" {
		notes = append(notes, dim.Render(fitLink(link, width)))
	}
	hint := "enter edit · ←→ version"
	if m.focus == focusSide {
		hint = "esc back · ←→ change"
	}
	hintLine := dim.Render(fit(hint, width))

	full := []string{""}
	full = append(full, notes...)
	if len(notes) > 0 {
		full = append(full, "")
	}
	full = append(full, hintLine)

	for _, tail := range [][]string{full, {"", hintLine}, nil} {
		if len(out)+len(tail) <= limit {
			return append(out, tail...)
		}
	}
	return out[:min(len(out), limit)]
}

// sideCandidate is one level the row can move to, with the tag that level names.
type sideCandidate struct {
	level policy.Level
	tag   string
}

// sideCandidates lists the release choices of a row, patch first. Empty for a
// floating tag or a digest move, which have no ladder to choose on.
func sideCandidates(r *Row) []sideCandidate {
	var out []sideCandidate
	for _, lv := range r.Update.AvailableTargets() {
		out = append(out, sideCandidate{level: lv, tag: r.Update.TagForTarget(lv)})
	}
	return out
}

// versionLines is the versions block: every candidate on its own line, the one
// the row writes now marked ◉. A row without a ladder gets the single delta it
// has; a row that could not be read says why instead.
func (m Model) versionLines(r *Row, width int) []string {
	dim := m.theme.dim()
	u := r.Update

	if u.IsUnreadable() {
		return []string{
			lipgloss.NewStyle().Foreground(m.theme.Unreadable).Render(fit("✗ tags could not be read", width)),
			dim.Render(fit("reason "+u.UnreadableMessage, width)),
		}
	}

	cands := sideCandidates(r)
	if len(cands) == 0 {
		return []string{
			dim.Render(fit("versions", width)),
			fit("  "+m.theme.VersionDelta(u.CurrentTag, u.LatestTag, r.Level), width),
		}
	}

	out := []string{dim.Render("versions")}
	for _, c := range cands {
		out = append(out, fit("  "+m.candidateLine(r, c), width))
	}
	return out
}

// candidateLine is one candidate: the choice marker, the level word in its
// colour, then the tag. Only the chosen one is bold.
func (m Model) candidateLine(r *Row, c sideCandidate) string {
	chosen := !r.NoTarget && c.level == r.Level

	glyph := m.theme.dim().Render("○")
	if chosen {
		glyph = m.theme.accent().Render("◉")
	}
	level := lipgloss.NewStyle().Foreground(m.theme.LevelColor(c.level)).Bold(chosen).Render(padRight(c.level.String(), 5))
	return glyph + " " + level + "  " + m.theme.sideText(c.tag, chosen)
}

// fieldLines are the editable fields, in the order the focus steps through them.
// The target only has a line while the sidebar holds the keyboard: from the list
// it is already on show as the ◉ above.
func (m Model) fieldLines(r *Row, width int) []string {
	var out []string
	if m.focus == focusSide && !r.NoTarget && len(sideCandidates(r)) > 0 {
		level := lipgloss.NewStyle().Foreground(m.theme.LevelColor(r.Target)).Bold(true).Render(targetLabel(r.Target))
		out = append(out, m.theme.sideValue("target", level, m.focused(fieldTarget), width))
	}
	if m.fieldVisible(fieldVersioning) {
		// Above the cap, because on this row it is the only field that can change
		// anything: an image ccu could not read has no target and no cap to reach.
		out = append(out, m.theme.sideValue("versioning", m.versioningValue(r), m.focused(fieldVersioning), width))
	}
	out = append(out, m.theme.sideValue("cap", m.capValue(r), m.focused(fieldCap), width))
	if r.Pin != "" {
		out = append(out, m.theme.sideValue("save to", m.scopeValue(r, width), m.focused(fieldScope), width))
	}
	return out
}

// stackedLines is the panel under the list, at most four lines: the image and
// its current tag, the candidates on one line, the versioning scheme where it is
// editable, and the cap with the scope it is remembered in.
func (m Model) stackedLines(r *Row, width, height int) []string {
	dim := m.theme.dim()
	u := r.Update

	name := u.ImageName
	if len(u.Services) > 0 {
		name = strings.Join(u.Services, ", ")
	}
	head := fit(m.theme.accent().Render(name)+dim.Render("  ·  "+displayImage(u.ImageName)+":"+u.CurrentTag), width)

	var second string
	switch {
	case u.IsUnreadable():
		second = lipgloss.NewStyle().Foreground(m.theme.Unreadable).Render("✗ " + u.UnreadableMessage)
	case len(sideCandidates(r)) == 0:
		second = m.theme.VersionDelta(u.CurrentTag, u.LatestTag, r.Level)
	default:
		var parts []string
		for _, c := range sideCandidates(r) {
			chosen := !r.NoTarget && c.level == r.Level
			glyph := dim.Render("○")
			if chosen {
				glyph = m.theme.accent().Render("◉")
			}
			level := lipgloss.NewStyle().Foreground(m.theme.LevelColor(c.level)).Bold(chosen).Render(c.level.String())
			parts = append(parts, glyph+" "+level+" "+m.theme.sideText(c.tag, chosen))
		}
		second = strings.Join(parts, "  ")
	}

	out := []string{head, fit(second, width)}
	if m.fieldVisible(fieldVersioning) {
		out = append(out, m.theme.sideValue("versioning", m.versioningValue(r), m.focused(fieldVersioning), width))
	}

	cap := m.theme.sideValue("cap", m.capValue(r), m.focused(fieldCap), width)
	if r.Pin != "" {
		cap += "  " + dim.Render("save to ") + m.scopeValue(r, width)
	}
	out = append(out, fit(cap, width))

	return out[:min(len(out), max(height, 1))]
}

// notesLink is where the user can read what this release changed: the release
// page when the image's forge has one, the repository itself otherwise. Nothing
// opens it — the sidebar only names it, so it can be copied out.
func notesLink(u check.Update) string {
	if release := u.ReleaseURL(); release != "" {
		return release
	}
	return u.SourceURL
}

// fitLink renders a link into the width the panel has. The scheme goes first —
// it is the same on every link ccu reports and costs eight of under forty
// columns. What will still not fit falls back to the releases list, then to the
// repository itself: a cut URL is no URL at all, while either of those is one,
// and the release is a click away from both.
func fitLink(link string, width int) string {
	short := stripScheme(link)
	if lipgloss.Width(short) <= width {
		return short
	}

	if i := strings.Index(short, "/releases/"); i > 0 {
		if list := short[:i+len("/releases")]; lipgloss.Width(list) <= width {
			return list
		}
	}
	if repo := repoOnly(short); lipgloss.Width(repo) < lipgloss.Width(short) && lipgloss.Width(repo) <= width {
		return repo
	}
	return fit(short, width)
}

// repoOnly keeps host, owner and repository and drops the path a release link
// adds to them.
func repoOnly(link string) string {
	parts := strings.Split(link, "/")
	if len(parts) <= 3 {
		return link
	}
	return strings.Join(parts[:3], "/")
}

// focused reports whether f is the field the arrow keys would change.
func (m Model) focused(f sideField) bool {
	return m.focus == focusSide && m.sideField == f
}

// versioningValue is how this image's tags are read. An image that was never
// given a scheme shows the run's default beside the word, since "default" on its
// own says nothing about what would change if it were stepped.
func (m Model) versioningValue(r *Row) string {
	focused := m.focused(fieldVersioning)

	name := m.versioningFor(r.Update.ImageName)
	if name == "" {
		return m.theme.sideText("default", focused) + m.theme.dim().Render("  "+string(m.defaultVersioning()))
	}
	return m.theme.sideText(string(name), focused)
}

// capValue is the ceiling this image may never move past, phrased as a rule
// rather than as a version number.
func (m Model) capValue(r *Row) string {
	focused := m.focused(fieldCap)
	if r.Pin == "" {
		return m.theme.sideText("off", focused)
	}

	value := m.theme.BadgeTight(r.Pin)

	// Spelled out because "major" only means something here: it lifts a ceiling
	// the global file set.
	if r.Pin == policy.LevelMajor {
		value += m.theme.dim().Render("  lifts the global cap")
	}
	return value
}

// scopeValue names the file the cap is remembered in, with the path beside it:
// "project" and "global" only mean something once the file is visible. Dropped
// rather than truncated when too narrow: a cut line eats the closing chevron.
func (m Model) scopeValue(r *Row, width int) string {
	focused := m.focused(fieldScope)

	name, path := "project", "  .ccu.yaml"
	if m.pinScopeOf(r.Update.ImageName) == pinGlobal {
		name, path = "global", "  ~/.config/ccu"
	}

	// What sideValue puts around the value, and therefore what it may not use.
	const chrome = 8 + 4
	if lipgloss.Width(name+path)+chrome > width {
		path = ""
	}
	return m.theme.sideText(name, focused) + m.theme.dim().Render(path)
}

// pinScopeOf reports which scope holds a cap for this image, so the cap field
// can say which of the two files the value came from. Project wins, the same
// way it wins when the two layers are merged.
func (m Model) pinScopeOf(image string) pinScope {
	if m.pins[pinProject].MaxLevel(image) != "" {
		return pinProject
	}
	return pinGlobal
}

func scopeLabel(s pinScope) string {
	if s == pinGlobal {
		return "global"
	}
	return "project"
}

// fileSummaryLines is the panel for a file header: what the file holds, by
// level, and what the keys do to the whole of it. A header has no image to
// describe, but it is where the cursor starts, so the panel must not open on
// an apology.
func (m Model) fileSummaryLines(width, height int) []string {
	dim := m.theme.dim()
	n := m.cursorNode()
	if n < 0 {
		return []string{dim.Render(fit("no image selected", width))}
	}
	g := m.groupInfo(n, false)

	counts := groupCountText(g.Shown, g.Total)
	if g.Selected > 0 {
		counts += fmt.Sprintf(" · %d ticked", g.Selected)
	}
	// The stacked panel gives a header one line: the file and its counts.
	if m.sidebarPlacement() == sidebarStacked || height < 3 {
		return []string{fit(m.theme.accent().Render(g.Label)+dim.Render("  ·  "+counts), width)}
	}

	out := []string{m.theme.sideTitle(g.Label, width), dim.Render(fit(counts, width)), ""}

	// One line per level the file has updates at, in the order of the tabs. Rows
	// the filter hides are counted too: the summary is about the file.
	byLevel := make(map[policy.Level]int)
	var order []policy.Level
	for _, r := range m.rows {
		if m.fileNode(r.FilePath()) != n || !m.rowEligible(r) {
			continue
		}
		l := policy.Level(strings.ToLower(strings.TrimSpace(r.Level.String())))
		if byLevel[l] == 0 {
			order = append(order, l)
		}
		byLevel[l]++
	}
	slices.SortStableFunc(order, func(a, b policy.Level) int { return levelRank(a) - levelRank(b) })
	for _, l := range order {
		word := lipgloss.NewStyle().Foreground(m.theme.LevelColor(l)).Render(padRight(string(l), 10))
		out = append(out, fit("  "+word+dim.Render(fmt.Sprintf("%3d", byLevel[l])), width))
	}

	// Only while the list has the keyboard: a phase that reads y/n must not have
	// the panel advertising keys it throws away.
	if m.phase == phaseBrowsing || m.phase == phaseScanning {
		hint := "space tick all · enter fold"
		if g.Collapsed {
			hint = "space tick all · enter unfold"
		}
		out = append(out, "", dim.Render(fit(hint, width)))
	}
	if len(out) > height {
		out = out[:max(height, 1)]
	}
	return out
}

// levelRank orders levels the way the filter tabs do, the loudest first, with
// everything that is not a version bump after them.
func levelRank(l policy.Level) int {
	switch l {
	case policy.LevelMajor:
		return 0
	case policy.LevelMinor:
		return 1
	case policy.LevelPatch:
		return 2
	case policy.LevelDigest:
		return 3
	case policy.LevelPin:
		return 4
	default:
		return 5
	}
}

// shortPath trims a compose file path to its last two segments — the directory
// and the file name are what identify a stack.
func shortPath(p string) string {
	parts := strings.Split(strings.ReplaceAll(p, "\\", "/"), "/")
	if len(parts) <= 2 {
		return strings.Join(parts, "/")
	}
	return strings.Join(parts[len(parts)-2:], "/")
}

// joinColumns places the two boxes side by side, drawn to the same height so
// their borders close level with each other.
func (m Model) joinColumns(left, right []string, leftInner, height int) string {
	inner := max(height-2, 1)
	rightInner := max(sidebarWidth(m.width)-boxChrome, 1)

	rb := m.theme.Box(right, rightInner, inner, m.focus == focusSide)

	// The list is not framed: it is the screen. It starts level with the panel's
	// top border, so the first file's rule and the border read as one line and
	// the list sits one blank row below the header, as it does without a panel.
	out := make([]string, 0, height)
	for i := range rb {
		l := ""
		if i < len(left) {
			l = left[i]
		}
		out = append(out, " "+padDisplay(fit(l, leftInner), leftInner)+strings.Repeat(" ", sidebarGutter)+rb[i])
	}
	for len(out) < height {
		out = append(out, "")
	}

	return strings.Join(out, "\n")
}

// sidebarGutter is the single blank column between the two boxes; their own
// borders do the separating.
const sidebarGutter = 1
