package tui

import (
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/p-arndt/compose-check-updates/internal/check"
	"github.com/p-arndt/compose-check-updates/internal/config"
	"github.com/p-arndt/compose-check-updates/internal/policy"
	"github.com/p-arndt/compose-check-updates/internal/scanner"
)

func newTestModel() Model {
	m := NewModel(scanner.Options{})
	m.phase = phaseBrowsing
	// No test may reach a real forge; the notes tests hand in a stub instead.
	m.fetchNotes = nil
	return m
}

// withFloatingListed is the model as a run that was asked to pin leaves it: the
// floating rows listed and their digests already resolved, so a test can look at
// them without driving the second scan.
func (m Model) withFloatingListed() Model {
	m.showFloating = true
	m.floatingResolved = true
	return m
}

func updateEvent(path, image, current, latest string, level policy.Level) scanEventMsg {
	return scanEventMsg{ev: scanner.Event{
		Kind:  scanner.EventUpdate,
		Path:  path,
		Level: level,
		Update: check.Update{
			FilePath:      path,
			ImageName:     image,
			FullImageName: image + ":" + current,
			RawLine:       "image: " + image + ":" + current,
			CurrentTag:    current,
			LatestTag:     latest,
		},
	}}
}

// levelEvent is an update whose per-level candidates are populated, i.e. one
// the target keys can actually move around.
func levelEvent(image, current, patch, minor, major string) scanEventMsg {
	ev := updateEvent("a/compose.yml", image, current, "", "")
	u := &ev.ev.Update
	u.PatchTag, u.MinorTag, u.MajorTag = patch, minor, major
	// The scanner offers the highest available tag, which is what the model then
	// re-points as the target changes.
	u.LatestTag = u.TagForTarget("major")
	ev.ev.Level = u.Level()
	return ev
}

func feed(t *testing.T, m Model, msgs ...tea.Msg) Model {
	t.Helper()
	for _, msg := range msgs {
		next, _ := m.Update(msg)
		var ok bool
		m, ok = next.(Model)
		require.True(t, ok)
	}
	return m
}

func keyMsg(s string) tea.KeyMsg {
	if s == " " {
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	}
	if s == "enter" {
		return tea.KeyMsg{Type: tea.KeyEnter}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// tickAll ticks every row the list shows that can be ticked. It is setup for
// the tests about what follows a selection; the keys that build one are space
// on a row and space on a file header, and have tests of their own.
func tickAll(m Model) Model {
	for _, ri := range m.visible {
		if m.rows[ri].Actionable() {
			m.rows[ri].Selected = true
		}
	}
	return m
}

// foldAll folds or unfolds every file, as pressing enter on each header would.
func foldAll(m Model, folded bool) Model {
	for _, n := range m.nodes {
		m.collapsed[n.key] = folded
	}
	m.rebuild(m.cursorKey())
	m.syncScroll()
	return m
}

// onHeader puts the cursor on the header of the file it is in.
func onHeader(t *testing.T, m Model) Model {
	t.Helper()
	i := m.headerIndex(m.cursorNode())
	require.GreaterOrEqual(t, i, 0, "no header to put the cursor on")
	m.cursor = i
	m.syncScroll()
	return m
}

// hintText is a hint set as the footer words it: "space tick", "←→ version".
func hintText(bs []key.Binding) []string {
	out := make([]string, 0, len(bs))
	for _, b := range bs {
		out = append(out, b.Help().Key+" "+b.Help().Desc)
	}
	return out
}

func rowNames(m Model) []string {
	var out []string
	for _, r := range m.rows {
		out = append(out, r.Update.FilePath+"/"+r.Update.ImageName)
	}
	return out
}

func visibleNames(m Model) []string {
	var out []string
	for _, i := range m.visible {
		out = append(out, m.rows[i].Update.ImageName)
	}
	return out
}

func TestUpdateEventsAppendSortedRows(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m,
		updateEvent("b/compose.yml", "redis", "7.0", "7.2", "minor"),
		updateEvent("a/compose.yml", "postgres", "15", "16", "major"),
		updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"),
	)

	assert.Equal(t, []string{
		"a/compose.yml/caddy",
		"a/compose.yml/postgres",
		"b/compose.yml/redis",
	}, rowNames(m))
	assert.Len(t, m.visible, 3)
}

func TestCursorStaysOnSameRowWhenRowInsertedAbove(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m,
		updateEvent("b/compose.yml", "redis", "7.0", "7.2", "minor"),
		updateEvent("c/compose.yml", "nginx", "1.24", "1.25", "minor"),
	)

	// Entries are [hdr b, redis, hdr c, nginx] — headers are navigable lines too.
	// The cursor starts on redis, the first row; two steps reach nginx.
	m = feed(t, m, keyMsg("j"), keyMsg("j"))
	require.Equal(t, "nginx", m.currentRow().Update.ImageName)

	// A row sorting above the cursor arrives mid-scan.
	m = feed(t, m, updateEvent("a/compose.yml", "postgres", "15", "16", "major"))

	assert.Equal(t, "nginx", m.currentRow().Update.ImageName)
	assert.Equal(t, 5, m.cursor)
}

func TestFilterTabsChangeVisibleRows(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m,
		updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"),
		updateEvent("a/compose.yml", "postgres", "15", "16", "major"),
		updateEvent("a/compose.yml", "redis", "7.0.1", "7.0.2", "patch"),
	)
	require.Equal(t, FilterAll, m.filter)
	require.Len(t, m.visible, 3)

	m = feed(t, m, keyMsg("2"))
	assert.Equal(t, FilterMajor, m.filter)
	assert.Equal(t, []string{"postgres"}, visibleNames(m))

	m = feed(t, m, keyMsg("3"))
	assert.Equal(t, []string{"caddy"}, visibleNames(m))

	m = feed(t, m, keyMsg("4"))
	assert.Equal(t, []string{"redis"}, visibleNames(m))

	m = feed(t, m, keyMsg("5")) // digest — matches nothing here
	assert.Empty(t, m.visible)
	assert.Equal(t, 0, m.cursor)

	m = feed(t, m, keyMsg("1"))
	assert.Equal(t, FilterAll, m.filter)
	assert.Len(t, m.visible, 3)
}

func TestSpaceOnAHeaderOnlyTicksVisibleRows(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m,
		updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"),
		updateEvent("a/compose.yml", "postgres", "15", "16", "major"),
	)

	m = feed(t, m, keyMsg("2"), keyMsg("k"), keyMsg(" ")) // major tab, onto the header, tick the file
	require.Equal(t, FilterMajor, m.filter)
	require.Nil(t, m.currentRow())

	assert.Equal(t, 1, m.selectedCount())
	assert.Len(t, m.selectedRows(), 1)
	assert.Equal(t, "postgres", m.selectedRows()[0].Update.ImageName)
}

func TestSpaceTicksARowAndAWholeFile(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m,
		updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"),
		updateEvent("a/compose.yml", "postgres", "15", "16", "major"),
	)

	// The cursor starts on the first row.
	require.Equal(t, "caddy", m.currentRow().Update.ImageName)
	m = feed(t, m, keyMsg(" "))
	assert.Equal(t, 1, m.selectedCount())
	m = feed(t, m, keyMsg(" "))
	assert.Equal(t, 0, m.selectedCount())

	// On the file header space ticks everything in it, and clears it again.
	m = feed(t, m, keyMsg("k"), keyMsg(" "))
	assert.Equal(t, 2, m.selectedCount())
	m = feed(t, m, keyMsg(" "))
	assert.Equal(t, 0, m.selectedCount())
}

func TestApplyResultsSetRowState(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m,
		updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"),
		updateEvent("a/compose.yml", "postgres", "15", "16", "major"),
	)
	m = tickAll(m)

	m.phase = phaseApplying
	m.applyActive = 2

	boom := errors.New("permission denied")
	m = feed(t, m,
		applyResultMsg{key: rowKey(m.rows[0])},
		applyResultMsg{key: rowKey(m.rows[1]), err: boom},
	)

	assert.Equal(t, RowApplied, m.rows[0].State)
	assert.NoError(t, m.rows[0].Err)
	assert.Equal(t, RowFailed, m.rows[1].State)
	assert.Equal(t, boom, m.rows[1].Err)

	// One row was written, so the restart question is asked, once, for the one
	// affected file.
	assert.Equal(t, phaseRestartPrompt, m.phase)
	assert.Len(t, m.affectedFiles(), 1)
}

func TestApplyAllFailedSkipsRestartPrompt(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"))
	m = tickAll(m)

	m.phase = phaseApplying
	m.applyActive = 1
	m = feed(t, m, applyResultMsg{key: rowKey(m.rows[0]), err: errors.New("nope")})

	assert.Equal(t, phaseDone, m.phase)
	assert.Empty(t, m.affectedFiles())
}

func TestAffectedFilesAreDeduplicated(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m,
		updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"),
		updateEvent("a/compose.yml", "postgres", "15", "16", "major"),
		updateEvent("b/compose.yml", "redis", "7.0", "7.2", "minor"),
	)
	for i := range m.rows {
		m.rows[i].State = RowApplied
	}

	files := m.affectedFiles()
	require.Len(t, files, 2)
	assert.Equal(t, "a/compose.yml", files[0].FilePath)
	assert.Equal(t, "b/compose.yml", files[1].FilePath)
}

func TestApplyWithNothingSelectedStaysBrowsing(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"))

	m = feed(t, m, keyMsg("a"))

	assert.Equal(t, phaseBrowsing, m.phase)
	assert.Equal(t, StatusWarn, m.statusKind)
	assert.NotEmpty(t, m.statusText)
}

func TestApplyWithSelectionOpensReviewThenWrites(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"))
	m = feed(t, m, keyMsg(" "))

	// a opens the review sheet; nothing is written yet.
	next, cmd := m.Update(keyMsg("a"))
	m = next.(Model)
	assert.Equal(t, phaseReview, m.phase)
	assert.Nil(t, cmd)
	assert.Equal(t, 0, m.applyActive)

	// enter on the sheet is what writes.
	next, cmd = m.Update(keyMsg("enter"))
	m = next.(Model)
	assert.Equal(t, phaseApplying, m.phase)
	assert.NotNil(t, cmd)
	assert.Equal(t, 1, m.applyActive)
}

// The safety property the whole rebinding exists for: enter is the key a user
// hits by reflex, so it must never reach the disk. On a row it opens the detail
// column rather than ticking, and space is what ticks.
func TestEnterNeitherTicksNorApplies(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"))
	m.width = 200 // a sidebar to open, so enter has somewhere to go
	m = moveToRow(t, m)

	next, cmd := m.Update(keyMsg("enter"))
	m = next.(Model)
	assert.Equal(t, focusSide, m.focus, "enter opens the detail column on a row")
	assert.Equal(t, 0, m.selectedCount(), "enter no longer ticks")
	assert.Equal(t, phaseBrowsing, m.phase, "enter must not start an apply")
	assert.Nil(t, cmd)
	assert.Equal(t, 0, m.applyActive)
	assert.Empty(t, m.applyQueue)

	// Back on the list, space ticks and enter still leaves the selection alone.
	m = feed(t, m, tea.KeyMsg{Type: tea.KeyEsc}, keyMsg(" "))
	require.Equal(t, focusList, m.focus)
	require.Equal(t, 1, m.selectedCount())
	next, cmd = m.Update(keyMsg("enter"))
	m = next.(Model)
	assert.Equal(t, 1, m.selectedCount())
	assert.Equal(t, phaseBrowsing, m.phase)
	assert.Nil(t, cmd)
}

// space ticks and `a` reviews: neither may write, and the review sheet must
// leave the selection exactly as it was.
func TestTickAndReviewNeverWrite(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m,
		updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"),
		updateEvent("a/compose.yml", "postgres", "15", "16", "major"),
	)
	m = feed(t, m, keyMsg("k")) // onto the file header

	next, cmd := m.Update(keyMsg(" "))
	m = next.(Model)
	assert.Equal(t, 2, m.selectedCount())
	assert.Equal(t, phaseBrowsing, m.phase)
	assert.Nil(t, cmd)
	assert.Equal(t, 0, m.applyActive)

	// a opens the sheet, esc backs out of it, and the selection survives.
	next, cmd = m.Update(keyMsg("a"))
	m = next.(Model)
	assert.Equal(t, phaseReview, m.phase)
	assert.Nil(t, cmd)
	assert.Equal(t, 0, m.applyActive)

	m = feed(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	assert.Equal(t, phaseBrowsing, m.phase)
	assert.Equal(t, 2, m.selectedCount(), "backing out of the sheet must not untick")
}

// Re-pointing a row clears its resolved digest, and Update() then refuses the
// stale tag/digest pair outright. Applying must therefore resolve first, or
// digest-pinned rows fail visibly.
//
// The image points at a dead local port so the resolve fails offline and fast:
// what matters is that the row reports a *fetch* failure, which only happens if
// ResolveDigest ran, and never Update()'s "refusing to update" refusal.
func TestApplyResolvesDigestsBeforeWriting(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	ev := updateEvent("a/compose.yml", "127.0.0.1:1/myrepo/myapp", "1.0", "2.0", "major")
	// A digest resolved for the OLD tag: exactly the state re-pointing leaves.
	ev.ev.Update.CurrentDigest = "sha256:aaaa"
	ev.ev.Update.LatestDigest = "sha256:bbbb"
	m = feed(t, m, ev)

	// The one path that writes: tick, a, then enter on the sheet.
	m = feed(t, m, keyMsg(" "), keyMsg("a"))
	next, cmd := m.Update(keyMsg("enter"))
	m = next.(Model)
	require.NotNil(t, cmd, "the row must actually be queued")
	assert.Equal(t, phaseApplying, m.phase, "the write runs off the UI thread")

	// The work is deferred into the command rather than done inside Update.
	// tea.Batch collapses a single command, so unwrap only if it batched.
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		require.Len(t, batch, 1)
		msg = batch[0]()
	}

	res, ok := msg.(applyResultMsg)
	require.True(t, ok)
	require.Error(t, res.err)
	assert.NotContains(t, res.err.Error(), "refusing to update",
		"a skipped ResolveDigest is what produces this refusal")
}

func TestCursorClampsAndEmptyListIsSafe(t *testing.T) {
	t.Parallel()

	m := newTestModel()

	// Nothing to move over: must not panic or index out of range.
	m = feed(t, m, keyMsg("k"), keyMsg("j"), keyMsg(" "))
	assert.Equal(t, 0, m.cursor)
	assert.Nil(t, m.currentRow())

	m = feed(t, m,
		updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"),
		updateEvent("a/compose.yml", "postgres", "15", "16", "major"),
	)

	m = feed(t, m, keyMsg("k"), keyMsg("k"))
	assert.Equal(t, 0, m.cursor)

	m = feed(t, m, keyMsg("j"), keyMsg("j"), keyMsg("j"), keyMsg("j"))
	assert.Equal(t, len(m.entries)-1, m.cursor)

	m = feed(t, m, tea.KeyMsg{Type: tea.KeyHome})
	assert.Equal(t, 0, m.cursor)

	m = feed(t, m, tea.KeyMsg{Type: tea.KeyEnd})
	assert.Equal(t, len(m.entries)-1, m.cursor)
}

func TestScanErrorsAreCollectedAndCounted(t *testing.T) {
	t.Parallel()

	m := NewModel(scanner.Options{})
	m = feed(t, m,
		scanEventMsg{ev: scanner.Event{Kind: scanner.EventDiscovered, Total: 2}},
		scanEventMsg{ev: scanner.Event{Kind: scanner.EventError, Path: "a", Err: errors.New("broken yaml")}},
		scanEventMsg{ev: scanner.Event{Kind: scanner.EventFileDone, Path: "b"}},
	)

	assert.Equal(t, 2, m.total)
	assert.Equal(t, 2, m.checked)
	require.Len(t, m.scanErrs, 1)
	assert.EqualError(t, m.scanErrs[0], "broken yaml")
}

func TestLogCaptureIsConcurrencySafe(t *testing.T) {
	t.Parallel()

	c := newLogCapture(slog.LevelWarn)
	log := slog.New(c)

	const goroutines, each = 8, 50
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for g := 0; g < goroutines; g++ {
		go func(g int) {
			defer wg.Done()
			for i := 0; i < each; i++ {
				log.Warn("Skipping (failed fetching tags)", "image", "img", "g", g)
			}
		}(g)
	}
	// Drain concurrently with the writers — this is what the UI's poll does.
	var wgd sync.WaitGroup
	wgd.Add(1)
	drained := 0
	go func() {
		defer wgd.Done()
		for i := 0; i < 20; i++ {
			drained += len(c.drain())
		}
	}()

	wg.Wait()
	wgd.Wait()
	drained += len(c.drain())

	assert.Equal(t, goroutines*each, drained, "no record may be lost or seen twice")
	assert.Len(t, c.all(), goroutines*each)
}

func TestLogCaptureFiltersBelowLevelAndFlattensAttrs(t *testing.T) {
	t.Parallel()

	c := newLogCapture(slog.LevelWarn)
	log := slog.New(c)

	log.Debug("noise")
	log.Info("also noise")
	log.Warn("Skipping (failed fetching tags)", "Image", "127.0.0.1:5000/myrepo/myapp")

	records := c.all()
	require.Len(t, records, 1, "debug and info must not be stored")
	assert.Contains(t, records[0].Error(), "Skipping (failed fetching tags)")
	assert.Contains(t, records[0].Error(), "Image=127.0.0.1:5000/myrepo/myapp")
}

func TestCaptureSlogInstallsAndRestoresDefault(t *testing.T) {
	t.Parallel()

	prev := slog.Default()

	c, restore := captureSlog(slog.LevelWarn)
	require.NotSame(t, prev, slog.Default(), "the terminal handler must be displaced")

	slog.Warn("Skipping (failed fetching tags)", "Image", "myapp")
	require.Len(t, c.all(), 1, "the record must be captured, not written to the terminal")

	restore()
	assert.Same(t, prev, slog.Default())
}

func TestCapturedLogsSurfaceInTheStatusLine(t *testing.T) {
	t.Parallel()

	c := newLogCapture(slog.LevelWarn)
	m := NewModel(scanner.Options{}).WithLogCapture(c)

	slog.New(c).Warn("Skipping (failed fetching tags)", "Image", "myapp")

	// The poll is what carries a record from the scan goroutines into the UI.
	m = feed(t, m, logPollMsg{})

	require.Len(t, m.scanErrs, 1)
	// The scanning line has no room for the message itself, so it points at the
	// key that shows every one of them instead.
	assert.Contains(t, footerText(m), "1 issue (i)")
	assert.Contains(t, plainText(m.issuesView()), "Skipping (failed fetching tags)")

	// Draining twice must not duplicate it.
	m = feed(t, m, logPollMsg{})
	assert.Len(t, m.scanErrs, 1)
}

func TestScanDoneMovesToBrowsing(t *testing.T) {
	t.Parallel()

	m := NewModel(scanner.Options{})
	m = feed(t, m, scanDoneMsg{})
	assert.Equal(t, phaseBrowsing, m.phase)
}

// rowFor finds a row by image name; the list is sorted, so index arithmetic in
// the target tests would be fragile.
func rowFor(t *testing.T, m Model, image string) *Row {
	t.Helper()
	for i := range m.rows {
		if m.rows[i].Update.ImageName == image {
			return &m.rows[i]
		}
	}
	t.Fatalf("no row for %q", image)
	return nil
}

func TestDefaultTargetIsMajor(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, levelEvent("traefik", "v2.9.3", "2.9.4", "2.11.0", "3.7.8"))

	// The historical behaviour — offer the highest version — must survive.
	assert.Equal(t, TargetMajor, m.target)
	assert.Equal(t, "3.7.8", rowFor(t, m, "traefik").Update.LatestTag)
	assert.Equal(t, policy.Level("major"), rowFor(t, m, "traefik").Level)
}

func TestGlobalTargetCyclingRepointsRows(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, levelEvent("traefik", "v2.9.3", "2.9.4", "2.11.0", "3.7.8"))
	require.Equal(t, "3.7.8", rowFor(t, m, "traefik").Update.LatestTag)

	m = feed(t, m, keyMsg("s")) // major → patch
	assert.Equal(t, TargetPatch, m.target)
	row := rowFor(t, m, "traefik")
	assert.Equal(t, "2.9.4", row.Update.LatestTag)
	assert.Equal(t, policy.Level("patch"), row.Level, "the badge must follow the selected tag")

	m = feed(t, m, keyMsg("s")) // patch → minor
	assert.Equal(t, "2.11.0", rowFor(t, m, "traefik").Update.LatestTag)
	assert.Equal(t, policy.Level("minor"), rowFor(t, m, "traefik").Level)

	m = feed(t, m, keyMsg("s")) // minor → major, back where we started
	assert.Equal(t, TargetMajor, m.target)
	assert.Equal(t, "3.7.8", rowFor(t, m, "traefik").Update.LatestTag)
}

func TestGlobalTargetDeselectsRowsWithNothingAtThatLevel(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m,
		levelEvent("traefik", "v2.9.3", "2.9.4", "2.11.0", "3.7.8"),
		levelEvent("postgres", "15", "", "", "16"), // major only
	)
	m = feed(t, m, keyMsg("k"), keyMsg(" ")) // onto the file header, tick the file
	require.Equal(t, 2, m.selectedCount())

	m = feed(t, m, keyMsg("s")) // → patch

	pg := rowFor(t, m, "postgres")
	assert.True(t, pg.NoTarget)
	assert.False(t, pg.Selected, "a row with no patch release must not stay selected")
	assert.False(t, pg.Actionable())
	assert.Empty(t, pg.Level)
	// Crucially it must not be applied with the major tag the user just moved off.
	for _, r := range m.selectedRows() {
		assert.NotEqual(t, "postgres", r.Update.ImageName)
	}
	require.Len(t, m.selectedRows(), 1)
	assert.Equal(t, "2.9.4", m.selectedRows()[0].Update.LatestTag)

	// Ticking the whole file again must still skip it.
	m = feed(t, m, keyMsg(" "), keyMsg(" "))
	require.True(t, rowFor(t, m, "traefik").Selected)
	assert.False(t, rowFor(t, m, "postgres").Selected)

	// Widening the target brings it back.
	m = feed(t, m, keyMsg("s"), keyMsg("s")) // → major
	assert.False(t, rowFor(t, m, "postgres").NoTarget)
	assert.Equal(t, "16", rowFor(t, m, "postgres").Update.LatestTag)
}

func TestToggleCannotSelectARowWithNoTarget(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, levelEvent("postgres", "15", "", "", "16"))
	m = feed(t, m, keyMsg("s")) // → patch, nothing available

	m = feed(t, m, keyMsg(" "))
	require.NotNil(t, m.currentRow())
	assert.Equal(t, 0, m.selectedCount())
}

func TestRowTargetCyclingStaysWithinAvailableTargets(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m,
		levelEvent("traefik", "v2.9.3", "2.9.4", "", "3.7.8"), // no minor release
		levelEvent("redis", "7.0.1", "7.0.2", "7.2.0", "8.0.0"),
	)

	// Cursor is on redis? Rows sort by image name: redis after traefik.
	require.Equal(t, "redis", m.rows[0].Update.ImageName)

	m = feed(t, m, keyMsg("j")) // off redis, the first row, onto traefik
	require.Equal(t, "traefik", m.currentRow().Update.ImageName)
	avail := m.currentRow().Update.AvailableTargets()
	require.Equal(t, []policy.Level{"patch", "major"}, avail)

	// The target is changed in the sidebar now, so the focus goes there first.
	// Forward from major wraps to patch, skipping the minor level it has no
	// release for.
	m.width = 200
	m = feed(t, m, keyMsg("enter"), keyMsg("l"))
	assert.Equal(t, "2.9.4", m.currentRow().Update.LatestTag)
	assert.Equal(t, policy.Level("patch"), m.currentRow().Level)

	m = feed(t, m, keyMsg("l"))
	assert.Equal(t, "3.7.8", m.currentRow().Update.LatestTag)
	assert.Equal(t, policy.Level("major"), m.currentRow().Level)

	// Backwards, too — and never onto a level the image does not have.
	for i := 0; i < 5; i++ {
		m = feed(t, m, keyMsg("h"))
		require.Contains(t, avail, m.currentRow().Target)
		require.False(t, m.currentRow().NoTarget)
	}

	// The other row was not touched by a per-row change.
	assert.Equal(t, "8.0.0", rowFor(t, m, "redis").Update.LatestTag)
}

func TestRowTargetCyclingRecoversARowWithNoGlobalTarget(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, levelEvent("postgres", "15", "", "", "16"))
	m = feed(t, m, keyMsg("s")) // → patch
	require.True(t, m.rows[0].NoTarget)

	// Per-image control is the point of the feature: the row can be pointed back
	// at the only level it actually has.
	m.width = 200
	m = feed(t, m, keyMsg("enter"), keyMsg("l"))
	assert.False(t, m.rows[0].NoTarget)
	assert.Equal(t, TargetMajor, m.rows[0].Target)
	assert.Equal(t, "16", m.rows[0].Update.LatestTag)
	assert.True(t, m.rows[0].Actionable())
}

func TestRowTargetIsANoopForDigestOnlyRows(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	ev := updateEvent("a/compose.yml", "myapp", "latest", "latest", "digest")
	ev.ev.Update.CurrentDigest = "sha256:aaaa"
	ev.ev.Update.LatestDigest = "sha256:bbbb"
	m = feed(t, m, ev)

	// No levels to choose between: the row must survive both keys unchanged.
	m.width = 200
	m = feed(t, m, keyMsg("s"), keyMsg("enter"), keyMsg("l"))
	assert.False(t, m.rows[0].NoTarget)
	assert.Equal(t, policy.Level("digest"), m.rows[0].Level)
	assert.Equal(t, "latest", m.rows[0].Update.LatestTag)
}

// frameHeight counts rendered rows. blockHeight trims trailing blanks, which is
// exactly what must NOT be ignored here: a frame one line off scrolls the alt
// screen and the UI shakes on every keypress.
func frameHeight(s string) int { return len(strings.Split(s, "\n")) }

func TestFrameIsExactlyTerminalHeight(t *testing.T) {
	t.Parallel()

	issue := scanEventMsg{ev: scanner.Event{
		Kind: scanner.EventError, Path: "x",
		Err: errors.New("a deliberately long failure message that has to wrap somewhere on a narrow terminal"),
	}}

	for _, rows := range []int{0, 1, 3, 50} {
		base := newTestModel()
		for i := 0; i < rows; i++ {
			base = feed(t, base, updateEvent(
				string(rune('a'+i%5))+"/compose.yml",
				"img"+string(rune('a'+i%26)), "1.0", "2.0", "major"))
		}
		base = feed(t, base, issue, issue, issue)

		for _, h := range []int{0, 1, 5, 8, 9, 12, 24, 40, 100} {
			for _, w := range []int{20, 40, 80, 200} {
				for _, mode := range []string{"plain", "help", "issues", "issues+help"} {
					m := base
					m.width, m.height = w, h
					m.showHelp = strings.Contains(mode, "help")
					m.showIssues = strings.Contains(mode, "issues")
					m.syncScroll()
					m.syncIssueScroll()

					v := m.View()
					assert.Equal(t, m.viewHeight(), frameHeight(v),
						"rows=%d h=%d w=%d mode=%s", rows, h, w, mode)
					if h >= minViewHeight {
						assert.Equal(t, h, frameHeight(v), "rows=%d h=%d w=%d mode=%s", rows, h, w, mode)
					}
					for _, l := range strings.Split(v, "\n") {
						require.LessOrEqual(t, lipgloss.Width(l), clampWidth(w),
							"a line wider than the terminal wraps and breaks the height")
					}
				}
			}
		}
	}
}

func TestFooterIsPinnedToTheLastRow(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"))
	m.width, m.height = 200, 40 // far taller than the two-entry list needs

	lines := strings.Split(m.View(), "\n")
	require.Len(t, lines, 40)

	// The hints are the final row however tall the terminal is: the frame pads
	// between the boxes and the bottom chrome rather than letting the chrome
	// float in the middle of the screen.
	assert.Contains(t, plainText(lines[39]), "? help")

	// The header is fixed chrome above the pane: the title with the strategy on
	// the first line, the filter tabs on the second. It must not scroll with the
	// list, or the strategy and the filters would be lost.
	assert.Contains(t, plainText(lines[0]), "strategy:")
	assert.Contains(t, plainText(lines[1]), "Major")
}

// browseKeys is the whole key set of the list, by what each key does. It is
// written out here on purpose: the set was cut down to what can be used without
// a help screen, and a key added to KeyMap has to be added here — and argued
// for — before the tests pass again.
var browseKeys = map[string][]string{
	"up":         {"up", "k"},
	"down":       {"down", "j"},
	"pageUp":     {"pgup"},
	"pageDown":   {"pgdown"},
	"home":       {"home"},
	"end":        {"end"},
	"toggle":     {" "},
	"details":    {"enter"},
	"left":       {"left", "h"},
	"right":      {"right", "l"},
	"filterTab":  {"1", "2", "3", "4", "5"},
	"filterNext": {"tab"},
	"filterPrev": {"shift+tab"},
	"target":     {"s"},
	"floating":   {"p"},
	"issues":     {"i"},
	"notes":      {"r"},
	"apply":      {"a"},
	"back":       {"esc"},
	"help":       {"?"},
	"quit":       {"q", "ctrl+c"},
}

// The keys read outside the list: the release notes pager and the restart
// question. They may reuse list keys, because the list is not listening then.
var modalKeys = map[string][]string{
	"notesClose":  {"esc", "q", "r"},
	"notesTop":    {"g", "home"},
	"notesBottom": {"G", "end"},
	"yes":         {"y"},
	"no":          {"n"},
}

// keyMapFields reads every binding off the KeyMap by reflection, so a field
// added to the struct cannot be missed by the tests below.
func keyMapFields(t *testing.T, k KeyMap) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	v := reflect.ValueOf(k)
	for i := 0; i < v.NumField(); i++ {
		b, ok := v.Field(i).Interface().(key.Binding)
		require.True(t, ok, "KeyMap.%s is not a key.Binding", v.Type().Field(i).Name)
		name := v.Type().Field(i).Name
		out[strings.ToLower(name[:1])+name[1:]] = b.Keys()
	}
	return out
}

// The key set is the product: thirty bindings in six help sections is what this
// test exists to prevent from growing back.
func TestTheKeySetIsExactlyTheDocumentedOne(t *testing.T) {
	t.Parallel()

	want := map[string][]string{}
	for name, keys := range browseKeys {
		want[name] = keys
	}
	for name, keys := range modalKeys {
		want[name] = keys
	}
	assert.Equal(t, want, keyMapFields(t, DefaultKeyMap()))

	// The same thing said as a flat set, which is what a user has to learn.
	var all []string
	for _, keys := range browseKeys {
		all = append(all, keys...)
	}
	assert.ElementsMatch(t, []string{
		"up", "k", "down", "j", "pgup", "pgdown", "home", "end",
		" ", "enter", "left", "h", "right", "l",
		"1", "2", "3", "4", "5", "tab", "shift+tab",
		"s", "a", "i", "r", "p",
		"?", "q", "ctrl+c", "esc",
	}, all)
}

// Two bindings answering the same key in the same phase means one of them
// silently never fires.
func TestNoKeyIsBoundTwiceInTheBrowsingPhase(t *testing.T) {
	t.Parallel()

	fields := keyMapFields(t, DefaultKeyMap())
	owner := map[string]string{}
	for name := range browseKeys {
		for _, s := range fields[name] {
			prev, taken := owner[s]
			assert.False(t, taken, "key %q is bound to both %s and %s", s, prev, name)
			owner[s] = name
		}
	}

	k := DefaultKeyMap()
	assert.NotContains(t, k.Apply.Keys(), "enter", "enter must never write to disk")
	// esc means "back" wherever it is read, and nothing else: it must never be
	// one of the keys that ends the program.
	assert.NotContains(t, k.Quit.Keys(), "esc", "esc goes back, it does not quit")
}

// The keys that were cut must be dead, not merely undocumented: none of them
// may move the cursor, tick, fold, filter, retarget or start anything.
func TestRemovedKeysDoNothing(t *testing.T) {
	t.Parallel()

	removed := []tea.KeyMsg{
		keyMsg("f"), keyMsg("z"), keyMsg("C"), keyMsg("E"), keyMsg("+"), keyMsg("_"), keyMsg("-"),
		keyMsg("u"), keyMsg("A"), keyMsg("t"), keyMsg("T"), keyMsg("n"),
		{Type: tea.KeyCtrlA}, {Type: tea.KeyCtrlN},
	}

	snapshot := func(m Model) string {
		var b strings.Builder
		fmt.Fprintf(&b, "%d %d %v %d %d %d %v %v %v %v|", m.cursor, m.filter, m.target, m.focus, m.sideField,
			m.phase, m.collapsed, m.showHelp, m.showIssues, m.showNotes)
		for _, r := range m.rows {
			fmt.Fprintf(&b, "%s %v %v %s %v|", r.Update.LatestTag, r.Selected, r.Target, r.Pin, r.State)
		}
		return b.String()
	}

	base, rec := sidebarModel(t)
	onRow := feed(t, base, keyMsg(" "))
	inDetails := feed(t, onRow, keyMsg("enter"))
	require.Equal(t, focusSide, inDetails.focus)
	header := feed(t, onRow, keyMsg("k"))
	require.Nil(t, header.currentRow())

	for name, m := range map[string]Model{"row": onRow, "header": header, "details": inDetails} {
		for _, msg := range removed {
			before := snapshot(m)
			next, cmd := m.Update(msg)
			assert.Equal(t, before, snapshot(next.(Model)), "%q changed the model on a %s", msg.String(), name)
			assert.Nil(t, cmd, "%q started something on a %s", msg.String(), name)
		}
	}
	assert.Empty(t, rec.writes, "and none of them wrote a cap")
}

// The hint footer is what makes the help dialog optional, so it must be on
// screen without pressing anything, and it must be about the line the cursor
// is on.
func TestKeyHintFooterIsAlwaysVisible(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"))
	m.width, m.height = 200, 24
	require.False(t, m.showHelp, "the footer must not depend on ?")
	require.NotNil(t, m.currentRow(), "the cursor starts on the first row")

	assert.Equal(t, []string{"space tick", "←→ version", "enter details", "a apply", "? help"},
		hintText(m.hintBindings()))
	assert.Contains(t, footerText(m), "space tick  ←→ version  enter details  a apply  ? help")

	// On a file header the same keys mean something else, and the footer says so.
	hdr := feed(t, m, keyMsg("k"))
	require.Nil(t, hdr.currentRow())
	assert.Contains(t, footerText(hdr), "space tick all  enter fold  a apply  ? help")
	assert.Contains(t, footerText(feed(t, hdr, keyMsg("enter"))), "enter unfold")

	// Both forms are budgeted for: the list never spills past its window.
	for _, mm := range []Model{m, feed(t, m, keyMsg("?"))} {
		assert.LessOrEqual(t, len(strings.Split(mm.listView(), "\n")), mm.listHeight())
		assert.LessOrEqual(t, mm.blockHeight(mm.View()), mm.height)
	}
}

// `i` is only worth a hint when there is something behind it.
func TestIssuesHintOnlyShowsWhenThereAreIssues(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"))
	m.width, m.height = 200, 24
	assert.NotContains(t, footerText(m), "i issues")
	assert.NotRegexp(t, `i\s+issues`, plainText(feed(t, m, keyMsg("?")).View()))

	m = feed(t, m, issueEvent("a", "broken yaml"))
	assert.Contains(t, footerText(m), "? help  i issues")
	assert.Contains(t, footerText(m), "1 issue (i)", "the count on the left stays")
	assert.Regexp(t, `i\s+issues`, plainText(feed(t, m, keyMsg("?")).View()))
}

// The help dialog is one small panel: every key the list reads, no headings, and
// short enough to take in at a glance.
func TestHelpDialogIsOneShortPanel(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"))

	for _, size := range [][2]int{{120, 30}, {80, 24}, {200, 50}} {
		m.width, m.height = size[0], size[1]
		exp := feed(t, m, keyMsg("?"))
		require.True(t, exp.showHelp)

		dialog := plainText(exp.helpDialog())
		for _, want := range []string{
			`↑↓\s+move`, `space\s+tick \(on a file: all\)`,
			`←→\s+version / fold`, `enter\s+details / fold`,
			`tab / 1-5\s+show level`, `s\s+strategy`,
			`a\s+review & apply`, `p\s+floating tags`,
			`r\s+release notes`,
			`esc\s+back`, `q\s+quit`,
			`pgup pgdn home end\s+jump`,
			`closes this`,
		} {
			assert.Regexp(t, want, dialog, "at %dx%d", size[0], size[1])
		}
		assert.LessOrEqual(t, exp.blockHeight(strings.Trim(exp.helpDialog(), "\n")), 14, "at %dx%d", size[0], size[1])
		assert.Equal(t, m.height, frameHeight(exp.View()))
		for _, line := range strings.Split(exp.View(), "\n") {
			assert.LessOrEqual(t, lipgloss.Width(line), m.width)
		}
	}
}

// Too narrow for two columns, the dialog stacks them and loses nothing.
func TestHelpPanelFallsBackToOneColumn(t *testing.T) {
	t.Parallel()

	k := DefaultKeyMap()
	entries := k.HelpEntries(true)
	theme := DefaultTheme()

	wide := theme.HelpPanel(entries, k.HelpJump(), 76)
	assert.Len(t, wide, len(entries)/2+1)

	narrow := theme.HelpPanel(entries, k.HelpJump(), 34)
	assert.Len(t, narrow, len(entries)+1)
	for i, e := range entries {
		assert.Contains(t, plainText(narrow[i]), e.Keys)
		assert.Contains(t, plainText(narrow[i]), e.Desc)
		assert.LessOrEqual(t, lipgloss.Width(narrow[i]), 34)
	}
}

// A terminal too short for the whole dialog still has to say how to leave it.
func TestHelpDialogOnAShortTerminalStillSaysHowToClose(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"))
	m.width, m.height = 60, 12
	m = feed(t, m, keyMsg("?"))

	assert.Contains(t, plainText(m.helpDialog()), "closes this")
	assert.Regexp(t, `↑↓\s+move`, plainText(m.helpDialog()))
	assert.Equal(t, 12, frameHeight(m.View()))
}

// The dialog covers the pane, so a key that would act on a row it is hiding has
// to be inert until it is closed — and esc has to close it rather than quit the
// program behind it.
func TestHelpDialogOwnsTheKeyboardUntilItIsClosed(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"))
	m.width, m.height = 200, 30
	m = moveToRow(t, m)

	open := feed(t, m, keyMsg("?"))
	require.True(t, open.showHelp)

	blocked := feed(t, open, keyMsg(" "))
	assert.False(t, blocked.currentRow().Selected, "space must not reach a row the dialog is covering")
	assert.True(t, blocked.showHelp)

	assert.False(t, feed(t, open, keyMsg("esc")).showHelp, "esc closes the dialog")
	assert.False(t, feed(t, open, keyMsg("?")).showHelp, "? toggles it shut again")
}

func TestHintFooterIsContextualPerPhase(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"))
	m.width = 200

	assert.Equal(t, hintText(m.keys.ListHints(false, false, true, false)), hintText(m.hintBindings()))

	// Applying is not offered while rows are still streaming in.
	m.phase = phaseScanning
	assert.Equal(t, []string{"space tick", "←→ version", "enter details", "? help"}, hintText(m.hintBindings()))

	m.phase = phaseApplying
	assert.Equal(t, m.keys.ApplyHints(), m.hintBindings())

	// The restart question accepts y/n only; advertising the list keys there
	// would name keys the phase throws away.
	m.phase = phaseRestartPrompt
	assert.Equal(t, m.keys.RestartHints(), m.hintBindings())
	v := plainText(m.View())
	assert.Contains(t, v, "y yes")
	assert.Contains(t, v, "n no")
	assert.NotContains(t, v, "space tick")
	assert.NotContains(t, v, "a apply")

	// The review sheet names its own three keys.
	m.phase = phaseBrowsing
	m = feed(t, m, keyMsg(" "), keyMsg("a"))
	require.Equal(t, phaseReview, m.phase)
	assert.Equal(t, []string{"space untick", "enter write", "esc back"}, hintText(m.hintBindings()))

	// And an empty list offers what still works on it.
	assert.Equal(t, []string{"? help", "q quit"}, hintText(newTestModel().hintBindings()))
}

// issueEvent is a scanner failure for one file.
func issueEvent(path, msg string) scanEventMsg {
	return scanEventMsg{ev: scanner.Event{Kind: scanner.EventError, Path: path, Err: errors.New(msg)}}
}

// The whole point: the status line shows one issue, the pane shows all of them.
func TestIssuesViewListsEveryIssue(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m,
		issueEvent("a", "broken yaml in a"),
		issueEvent("b", "broken yaml in b"),
		issueEvent("c", "broken yaml in c"),
	)
	m.width, m.height = 100, 30
	require.Len(t, m.scanErrs, 3)

	assert.Contains(t, footerText(m), "3 issues (i)")

	m = feed(t, m, keyMsg("i"))
	require.True(t, m.showIssues)

	pane := plainText(m.issuesView())
	for i, want := range []string{"broken yaml in a", "broken yaml in b", "broken yaml in c"} {
		assert.Contains(t, pane, want)
		assert.Contains(t, pane, fmt.Sprintf("%d. ", i+1), "entries are numbered so 3 of 3 is visible")
	}
	assert.Contains(t, plainText(m.View()), "broken yaml in c")
}

// Captured slog records carry the image and path as attributes; a pane that
// only showed the message would be no better than the truncated status line.
func TestIssuesViewShowsRecordAttributes(t *testing.T) {
	t.Parallel()

	c := newLogCapture(slog.LevelWarn)
	m := NewModel(scanner.Options{}).WithLogCapture(c)
	m.width, m.height = 100, 30

	slog.New(c).Warn("Skipping (failed fetching tags)",
		"Image", "127.0.0.1:5000/myrepo/myapp", "Path", "tests/docker-compose.yml")
	m = feed(t, m, logPollMsg{}, keyMsg("i"))
	require.True(t, m.showIssues)

	pane := plainText(m.issuesView())
	assert.Contains(t, pane, "Skipping (failed fetching tags)")
	assert.Contains(t, pane, "Image=127.0.0.1:5000/myrepo/myapp")
	assert.Contains(t, pane, "Path=tests/docker-compose.yml")
}

func TestIssuesViewTogglesAndSwapsTheFooter(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"), issueEvent("a", "broken yaml"))
	m.width, m.height = 200, 24

	list := hintText(m.keys.ListHints(false, false, true, true))
	assert.Equal(t, list, hintText(m.hintBindings()))

	m = feed(t, m, keyMsg("i"))
	require.True(t, m.showIssues)
	assert.Equal(t, []string{"↑↓ move", "esc back", "q quit"}, hintText(m.hintBindings()))
	v := plainText(m.View())
	assert.Contains(t, v, "esc back", "the way out must be on screen")
	assert.NotContains(t, v, "a apply", "list keys the pane ignores must not be advertised")

	// esc goes back rather than quitting, and the list is where it was.
	m = feed(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	assert.False(t, m.showIssues)
	assert.NotEqual(t, phaseDone, m.phase)
	assert.Equal(t, list, hintText(m.hintBindings()))
	assert.Contains(t, plainText(m.View()), "caddy")

	// `i` toggles it closed too.
	m = feed(t, m, keyMsg("i"))
	require.True(t, m.showIssues)
	m = feed(t, m, keyMsg("i"))
	assert.False(t, m.showIssues)

	// q still quits from inside the pane.
	q := feed(t, m, keyMsg("i"), keyMsg("q"))
	assert.Equal(t, phaseDone, q.phase)
}

func TestIssuesKeyIsANoopWithoutIssues(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"))
	m.width, m.height = 100, 24

	m = feed(t, m, keyMsg("i"))
	assert.False(t, m.showIssues, "an empty pane the user has to escape is worse than nothing")
	assert.Contains(t, m.statusText, "no issues")
	assert.Contains(t, plainText(m.View()), "caddy")

	// And the pane itself still renders an empty state if it is ever forced open.
	m.showIssues = true
	assert.NotEmpty(t, m.issuesView())
	assert.Equal(t, m.viewHeight(), frameHeight(m.View()))
}

func TestIssuesPaneScrollsAndClampsTheCursor(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	for i := 0; i < 40; i++ {
		m = feed(t, m, issueEvent("f", fmt.Sprintf("issue number %d with a fairly long message attached to it", i)))
	}
	m.width, m.height = 60, 16
	m = feed(t, m, keyMsg("i"))
	require.True(t, m.showIssues)

	lines, starts := m.issueLines()
	require.Greater(t, len(lines), m.listHeight(), "the pane must actually need scrolling")

	for i := 0; i < 60; i++ {
		m = feed(t, m, keyMsg("j"))
		require.GreaterOrEqual(t, m.issueCursor, 0)
		require.Less(t, m.issueCursor, len(m.scanErrs))
		require.GreaterOrEqual(t, m.issueOffset, 0)
		require.LessOrEqual(t, len(strings.Split(m.issuesView(), "\n")), m.listHeight())
		require.Equal(t, m.viewHeight(), frameHeight(m.View()))
	}
	assert.Equal(t, len(m.scanErrs)-1, m.issueCursor)

	for i := 0; i < 60; i++ {
		m = feed(t, m, keyMsg("k"))
		require.GreaterOrEqual(t, m.issueCursor, 0)
		require.Equal(t, m.viewHeight(), frameHeight(m.View()))
	}
	assert.Equal(t, 0, m.issueCursor)
	assert.Equal(t, 0, m.issueOffset)

	m = feed(t, m, tea.KeyMsg{Type: tea.KeyEnd})
	assert.Equal(t, len(m.scanErrs)-1, m.issueCursor)
	// The last entry must actually be on screen, not scrolled past.
	last := starts[len(starts)-1]
	assert.LessOrEqual(t, m.issueOffset, last)
	assert.Less(t, last, m.issueOffset+m.listHeight())

	m = feed(t, m, tea.KeyMsg{Type: tea.KeyHome})
	assert.Equal(t, 0, m.issueCursor)
	assert.Equal(t, 0, m.issueOffset)
}

func TestWrapPlainNeverExceedsWidth(t *testing.T) {
	t.Parallel()

	long := "Skipping (failed fetching tags) (Image=127.0.0.1:5000/a/very/long/repository/name/that/never/ends, Path=x)"
	for _, w := range []int{-1, 0, 1, 3, 10, 40} {
		for _, l := range wrapPlain(long, w) {
			require.LessOrEqual(t, len([]rune(l)), max(w, 1), "width %d", w)
		}
	}
	assert.Equal(t, []string{""}, wrapPlain("   ", 10), "blank input still yields one line")
	assert.Equal(t, []string{"a b", "c"}, wrapPlain("a b c", 3))
}

func TestRestartPromptAnswers(t *testing.T) {
	t.Parallel()

	base := newTestModel()
	base = feed(t, base, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"))
	base.rows[0].State = RowApplied
	base.phase = phaseRestartPrompt
	base.width, base.height = 120, 30

	yes := feed(t, base, keyMsg("y"))
	assert.Equal(t, phaseRestarting, yes.phase)
	require.Len(t, yes.restartTargets, 1)
	assert.Equal(t, "a/compose.yml", yes.restartTargets[0].FilePath)

	no := feed(t, base, keyMsg("n"))
	assert.Equal(t, phaseBrowsing, no.phase, "n returns to the list instead of quitting")
	assert.Empty(t, no.restartTargets)
	assert.Contains(t, plainText(no.View()), "caddy", "the images are still shown")

	quit := feed(t, base, keyMsg("q"))
	assert.Equal(t, phaseDone, quit.phase)
	assert.Empty(t, quit.restartTargets)
}

// Declining the restart and applying more must restart every stack written in
// the session, not only the last batch.
func TestRestartAfterDeclineCoversEarlierApplies(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m,
		updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"),
		updateEvent("b/compose.yml", "redis", "7.0", "7.2", "minor"),
	)
	m.rows[0].State = RowApplied
	m.phase = phaseRestartPrompt

	m = feed(t, m, keyMsg("n"))
	require.Equal(t, phaseBrowsing, m.phase)

	m.rows[1].State = RowApplied
	m.phase = phaseRestartPrompt
	m = feed(t, m, keyMsg("y"))
	require.Len(t, m.restartTargets, 2)
}

// capWrite is one call the pin keys would have made. Tests record these rather
// than letting the model near the user's config file — which is the reason the
// writer is a field on the Model at all.
type capWrite struct {
	scope pinScope
	image string
	level policy.Level
}

type capRecorder struct {
	writes []capWrite
	err    error
}

func (c *capRecorder) set(scope pinScope, image string, max policy.Level) error {
	c.writes = append(c.writes, capWrite{scope: scope, image: image, level: max})
	return c.err
}

// pinModel is a browsing model with one row that has a release at every level,
// the cursor parked on it, and a recorder standing in for the config writer.
func pinModel(t *testing.T) (Model, *capRecorder) {
	t.Helper()

	rec := &capRecorder{}
	m := newTestModel()
	m.setCap = rec.set
	m = feed(t, m, levelEvent("library/traefik", "v2.9.3", "2.9.4", "2.11.0", "3.7.8"))
	return moveToRow(t, m), rec
}

// moveToRow walks the cursor down until it leaves the tree headers and lands on
// the first row, so a test does not have to know how deep the path nests.
func moveToRow(t *testing.T, m Model) Model {
	t.Helper()
	for i := 0; i < len(m.entries); i++ {
		if m.currentRow() != nil {
			return m
		}
		m = feed(t, m, keyMsg("j"))
	}
	require.NotNil(t, m.currentRow(), "no row to put the cursor on")
	return m
}

// sidebarModel parks the cursor on a row and gives the sidebar room to render,
// so a test can open the detail column the way a user would.
func sidebarModel(t *testing.T) (Model, *capRecorder) {
	t.Helper()
	m, rec := pinModel(t)
	m.width = 200
	return m, rec
}

func TestEnterMovesFocusToTheSidebarAndEscBack(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	require.Equal(t, focusList, m.focus)

	m = feed(t, m, keyMsg("enter"))
	assert.Equal(t, focusSide, m.focus, "enter on a row hands the keyboard to the sidebar")

	m = feed(t, m, keyMsg("enter"))
	assert.Equal(t, focusSide, m.focus, "enter inside the column does nothing")

	m = feed(t, m, keyMsg("esc"))
	assert.Equal(t, focusList, m.focus, "esc gives it back")
}

// A header describes no image, so there is nothing beside it to focus: enter
// folds the file and the keyboard stays on the list.
func TestEnterOnAHeaderKeepsTheListFocus(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	m.cursor = 0
	require.Nil(t, m.currentRow(), "this test needs the cursor on a header")

	m = feed(t, m, keyMsg("enter"))
	assert.Equal(t, focusList, m.focus)
	assert.Equal(t, 0, m.cursor)
	assert.True(t, m.collapsed[m.cursorGroup()])
}

// A terminal with no room for the sidebar in any layout has none to focus, and
// the keyboard must not land somewhere the user cannot see.
func TestEnterStaysOnTheListWhenTheSidebarIsTooNarrowToDraw(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	m.width = sidebarMinStacked - 1
	require.Equal(t, sidebarNowhere, m.sidebarPlacement())

	m = feed(t, m, keyMsg("enter"))
	assert.Equal(t, focusList, m.focus)
}

// Between the two widths the sidebar moves under the list rather than away. The
// cap and the per-image target have no keys of their own, so a layout that
// dropped it would take the settings with it.
func TestEnterReachesTheStackedSidebar(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	m.width = sidebarMinTotal - 1
	require.Equal(t, sidebarStacked, m.sidebarPlacement())
	require.Zero(t, sidebarWidth(m.width), "no room for a second column at this width")

	m = feed(t, m, keyMsg("enter"))
	assert.Equal(t, focusSide, m.focus)
}

// With no cap set there is no scope to choose, so the field is not drawn and
// must not be stopped on: a cursor on a line the user cannot see reads as a
// dead keypress.
func TestSidebarSkipsTheScopeFieldUntilACapExists(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	m = feed(t, m, keyMsg("enter"))
	require.Equal(t, fieldTarget, m.sideField)

	m = feed(t, m, keyMsg("j"))
	assert.Equal(t, fieldCap, m.sideField)

	m = feed(t, m, keyMsg("j"))
	assert.Equal(t, fieldTarget, m.sideField, "the scope field is skipped while there is no cap")

	m = feed(t, m, keyMsg("k"))
	assert.Equal(t, fieldCap, m.sideField)
}

func TestSidebarReachesTheScopeFieldOnceACapIsSet(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	m = feed(t, m, keyMsg("enter"), keyMsg("j"), keyMsg("l"))
	require.NotEmpty(t, m.currentRow().Pin, "the cap should be set now")

	m = feed(t, m, keyMsg("j"))
	assert.Equal(t, fieldScope, m.sideField)
}

func TestSidebarTargetFieldRetargetsTheRow(t *testing.T) {
	t.Parallel()

	m, rec := sidebarModel(t)
	m = feed(t, m, keyMsg("enter"))
	before := m.currentRow().Update.LatestTag

	m = feed(t, m, keyMsg("l"))
	assert.NotEqual(t, before, m.currentRow().Update.LatestTag, "→ on the target field picks another release")
	assert.Empty(t, rec.writes, "changing the target alone writes nothing to disk")
}

// The cap names its own level. Reading it off the target field is what made the
// two fields impossible to tell apart, so the first step from "off" is the
// lowest level and never whatever the target happens to show.
func TestSidebarCapFieldStepsThroughLevelsIndependentOfTheTarget(t *testing.T) {
	t.Parallel()

	m, rec := sidebarModel(t)
	m = feed(t, m, keyMsg("enter"))
	require.Equal(t, TargetMajor, m.currentRow().Target, "this test needs the target on major")

	m = feed(t, m, keyMsg("j"), keyMsg("l"))
	require.Len(t, rec.writes, 1)
	assert.Equal(t, policy.LevelPatch, rec.writes[0].level, "first step off is patch, not the target's major")
	assert.Equal(t, pinProject, rec.writes[0].scope, "a new cap goes to the narrower file")
	assert.Equal(t, "library/traefik", rec.writes[0].image)
	assert.Equal(t, StatusSuccess, m.statusKind)

	m = feed(t, m, keyMsg("l"))
	assert.Equal(t, policy.LevelMinor, rec.writes[len(rec.writes)-1].level)

	// Nothing in semver sits above major, so capping at it would say exactly what
	// no cap says. The cycle wraps back to off instead of offering a no-op.
	m = feed(t, m, keyMsg("l"))
	assert.Equal(t, policy.Level(""), rec.writes[len(rec.writes)-1].level)
}

// Major is not a no-op in one case: the project file overrides the global one,
// so a project cap of major is how a project lifts a global ceiling. It is
// offered exactly when it would mean that, and not otherwise.
func TestCapOffersMajorOnlyToLiftAGlobalCap(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	assert.NotContains(t, m.capChoicesFor("library/traefik"), policy.LevelMajor,
		"with no global cap, major would say the same as off")

	m = m.WithPins(
		config.Config{},
		config.Config{Images: map[string]policy.Image{"library/traefik": {Max: policy.LevelMinor}}},
	)
	assert.Contains(t, m.capChoicesFor("library/traefik"), policy.LevelMajor,
		"with a global cap in force, major is how the project lifts it")
}

// A cap is a ceiling on the image, so it has to bind the selection too —
// otherwise `a` would write exactly the release the user just forbade.
func TestSettingACapPullsTheTargetDownToIt(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	m = feed(t, m, keyMsg("enter"))
	require.Equal(t, TargetMajor, m.currentRow().Target)

	m = feed(t, m, keyMsg("j"), keyMsg("l")) // cap -> patch
	assert.Equal(t, TargetPatch, m.currentRow().Target)
	assert.Equal(t, "2.9.4", m.currentRow().Update.LatestTag)
}

func TestSidebarScopeFieldMovesAnExistingCap(t *testing.T) {
	t.Parallel()

	m, rec := sidebarModel(t)
	m = feed(t, m, keyMsg("enter"), keyMsg("j"), keyMsg("l")) // cap on, project
	m = feed(t, m, keyMsg("j"))                               // onto the scope field
	require.Equal(t, fieldScope, m.sideField)

	rec.writes = nil
	m = feed(t, m, keyMsg("l"))

	// Cleared where it was before being written where it is going, so the image
	// is never capped in two files at once.
	require.GreaterOrEqual(t, len(rec.writes), 2)
	assert.Equal(t, pinProject, rec.writes[0].scope)
	assert.Equal(t, policy.Level(""), rec.writes[0].level)
	last := rec.writes[len(rec.writes)-1]
	assert.Equal(t, pinGlobal, last.scope)
	assert.Equal(t, policy.LevelPatch, last.level)
}

func TestSidebarCapCyclesBackToOff(t *testing.T) {
	t.Parallel()

	m, rec := sidebarModel(t)
	m = feed(t, m, keyMsg("enter"), keyMsg("j"))

	m = feed(t, m, keyMsg("l"))
	require.NotEmpty(t, m.currentRow().Pin, "the row should now be capped")

	m = feed(t, m, keyMsg("h"))
	assert.Empty(t, m.currentRow().Pin, "stepping back off the levels stops capping")
	last := rec.writes[len(rec.writes)-1]
	assert.Equal(t, policy.Level(""), last.level)
}

func TestSidebarCapWriteFailureIsAStatusError(t *testing.T) {
	t.Parallel()

	m, rec := sidebarModel(t)
	rec.err = errors.New("permission denied writing .ccu.yaml")

	m = feed(t, m, keyMsg("enter"), keyMsg("j"), keyMsg("l"))

	assert.Equal(t, StatusError, m.statusKind)
	assert.Contains(t, footerText(m), "permission denied writing .ccu.yaml")
	assert.Empty(t, m.currentRow().Pin, "a failed write must not leave the row looking capped")
}

// The detail column claims only the keys it needs. A key it does not claim has
// to reach the list, or opening the column would trap the user in a mode.
func TestSidebarPassesUnclaimedKeysToTheList(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	m = feed(t, m, keyMsg("enter"))
	require.Equal(t, focusSide, m.focus)
	require.Equal(t, TargetMajor, m.target)

	m = feed(t, m, keyMsg("s"))
	assert.NotEqual(t, TargetMajor, m.target, "the strategy key still reaches the list")
	assert.Equal(t, focusSide, m.focus, "and the keyboard stays in the column")

	assert.True(t, feed(t, m, keyMsg("?")).showHelp, "help opens from the column too")
}

// The column reads the arrows and esc, nothing else. space and enter in
// particular must not fall through to the list: ticking the row from inside a
// field would be a surprise.
func TestSpaceAndEnterDoNothingInTheColumn(t *testing.T) {
	t.Parallel()

	m, rec := sidebarModel(t)
	m = feed(t, m, keyMsg("enter"))
	before := m.currentRow().Update.LatestTag

	m = feed(t, m, keyMsg(" "), keyMsg("enter"))
	assert.False(t, m.currentRow().Selected, "the row is not ticked from the column")
	assert.Equal(t, before, m.currentRow().Update.LatestTag, "and the field is not stepped")
	assert.Equal(t, focusSide, m.focus)
	assert.Empty(t, rec.writes)
}

// The footer has to advertise the keys that actually work right now. While the
// sidebar holds the keyboard, that is its own set and not the list's.
func TestSidebarFocusSwapsTheFooterHints(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	assert.Equal(t, hintText(m.keys.ListHints(false, false, true, false)), hintText(m.hintBindings()))

	m = feed(t, m, keyMsg("enter"))
	assert.Equal(t, []string{"↑↓ field", "←→ change", "esc back"}, hintText(m.hintBindings()))
}

func TestSidebarRendersTheCurrentImage(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	out := plainText(strings.Join(m.sidebarLines(sidebarWidth(m.width)-boxChrome, 20), "\n"))

	assert.Contains(t, out, "library/traefik")
	assert.Contains(t, out, "versions")
	assert.Contains(t, out, "cap")
	assert.Contains(t, out, "off", "an uncapped image reads as cap off")
	assert.NotContains(t, out, "save to", "the scope has nothing to answer until a cap exists")

	// The value the arrow keys would change is between chevrons, which is the
	// only thing on the frame saying the field is editable at all.
	assert.Contains(t, out, "‹")
	assert.Contains(t, out, "›")
}

// The panel says how to reach it only while the list still has the keyboard;
// once the sidebar holds it, the footer names the same keys.
func TestSidebarHintOnlyShowsWhileTheListHasFocus(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	assert.Contains(t, plainText(strings.Join(m.sidebarLines(40, 20), "\n")), "enter edit · ←→ version")

	m = feed(t, m, keyMsg("enter"))
	assert.NotContains(t, plainText(strings.Join(m.sidebarLines(40, 20), "\n")), "enter edit · ←→ version")
	assert.Contains(t, plainText(strings.Join(m.sidebarLines(40, 20), "\n")), "esc back · ←→ change")
}

func TestHelpDialogSwapsTheFooterHints(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"))
	m.width, m.height = 200, 30

	assert.Equal(t, hintText(m.keys.ListHints(false, false, true, false)), hintText(m.hintBindings()))
	assert.Equal(t, []string{"? close", "esc back"}, hintText(feed(t, m, keyMsg("?")).hintBindings()))
}

// enter on a row is the way into the detail column.
func TestEnterOpensTheDetailColumnOnARow(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	require.NotNil(t, m.currentRow())

	m = feed(t, m, keyMsg("enter"))
	assert.Equal(t, focusSide, m.focus)
}

// →/l on a row change that row's version, one bump at a time, without leaving
// the list.
func TestRightChangesTheRowsVersion(t *testing.T) {
	t.Parallel()

	for _, k := range []string{"right", "l"} {
		t.Run(k, func(t *testing.T) {
			t.Parallel()

			m, _ := sidebarModel(t)
			require.NotNil(t, m.currentRow())
			before := m.currentRow().Update.LatestTag

			m = feed(t, m, keyMsg(k))
			assert.Equal(t, focusList, m.focus, "the arrow stays on the list")
			assert.NotEqual(t, before, m.currentRow().Update.LatestTag, "→ moves the row's version")

			m = feed(t, m, keyMsg("left"))
			assert.Equal(t, before, m.currentRow().Update.LatestTag, "← moves it back")
		})
	}
}

// ←/→ in the column step the options of the field under the cursor. A column of
// settings is walked along, not folded, so the arrows are worth more here than a
// second way out — which esc already is.
func TestArrowsStepTheColumnsOptions(t *testing.T) {
	t.Parallel()

	for _, keys := range [][2]string{{"right", "left"}, {"l", "h"}} {
		t.Run(keys[0], func(t *testing.T) {
			t.Parallel()

			m, _ := sidebarModel(t)
			m = feed(t, m, keyMsg("enter"))
			require.Equal(t, focusSide, m.focus)
			before := m.currentRow().Update.LatestTag

			m = feed(t, m, keyMsg(keys[0]))
			assert.Equal(t, focusSide, m.focus, "the arrow must not leave the column")
			assert.NotEqual(t, before, m.currentRow().Update.LatestTag, "→ steps to the next option")

			m = feed(t, m, keyMsg(keys[1]))
			assert.Equal(t, focusSide, m.focus)
			assert.Equal(t, before, m.currentRow().Update.LatestTag, "← steps back")
		})
	}
}

// With the arrows spent on the options, esc is the way out of the column.
func TestEscLeavesTheDetailColumn(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	m = feed(t, m, keyMsg("enter"))
	require.Equal(t, focusSide, m.focus)

	m = feed(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	assert.Equal(t, focusList, m.focus)
	assert.NotEqual(t, phaseDone, m.phase, "esc goes back, it never quits")
}

// On a header the tree keys still walk the tree: there is no column to open
// beside a directory.
func TestRightStillExpandsOnAHeader(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	m.cursor = 0
	require.Nil(t, m.currentRow())
	m = feed(t, m, keyMsg("left")) // fold it first, so there is something to expand
	require.NotEmpty(t, m.collapsed)

	m = feed(t, m, keyMsg("right"))
	assert.NotEqual(t, focusSide, m.focus)
	assert.False(t, m.collapsed[m.cursorGroup()], "→ on a header expands it")
}

// With no column to open, enter on a row has nowhere to go, and →/l still
// change the row's version rather than doing nothing.
func TestRightChangesTheVersionWhenTheColumnIsTooNarrow(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	m.width = sidebarMinStacked - 1
	require.Equal(t, sidebarNowhere, m.sidebarPlacement())
	require.NotNil(t, m.currentRow())
	before := m.currentRow().Update.LatestTag

	m = feed(t, m, keyMsg("enter"))
	assert.Equal(t, focusList, m.focus)

	m = feed(t, m, keyMsg("right"))
	assert.Equal(t, focusList, m.focus)
	assert.NotEqual(t, before, m.currentRow().Update.LatestTag)
}

// footerText is the bottom chrome as the user reads it: the state, the issue
// count and the key hints.
func footerText(m Model) string { return plainText(strings.Join(m.footerLines(), "\n")) }

// blockHeight counts the rows a rendered block occupies, trailing blank lines
// aside.
func (m Model) blockHeight(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(strings.TrimRight(s, "\n"), "\n") + 1
}

// A row is what every key acts on, so that is where the cursor starts — and
// stays, on whichever row is first, while the scan is still sorting rows in
// above it.
func TestCursorStartsOnTheFirstRowWhileTheScanStreamsIn(t *testing.T) {
	t.Parallel()

	m := NewModel(scanner.Options{})
	m.fetchNotes = nil
	m = feed(t, m, tea.WindowSizeMsg{Width: 120, Height: 30},
		updateEvent("b/compose.yml", "redis", "7.0", "7.2", "minor"))
	require.NotNil(t, m.currentRow(), "not on the file header")
	assert.Equal(t, "redis", m.currentRow().Update.ImageName)

	// A file sorting above arrives: the first row is a different one now.
	m = feed(t, m, updateEvent("a/compose.yml", "postgres", "15", "16", "major"))
	assert.Equal(t, "postgres", m.currentRow().Update.ImageName)
	assert.Equal(t, 1, m.cursor)
	assert.Zero(t, m.offset, "and its header is on screen above it")

	// Once the user has taken the cursor, it is theirs: it follows the row it
	// is on, wherever new rows land.
	m = feed(t, m, keyMsg("j"), keyMsg("j"))
	require.Equal(t, "redis", m.currentRow().Update.ImageName)
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"))
	assert.Equal(t, "redis", m.currentRow().Update.ImageName)

	// Any key counts, not only movement: a tick must not be left behind either.
	n := NewModel(scanner.Options{})
	n.fetchNotes = nil
	n = feed(t, n, updateEvent("b/compose.yml", "redis", "7.0", "7.2", "minor"), keyMsg(" "))
	n = feed(t, n, updateEvent("a/compose.yml", "postgres", "15", "16", "major"))
	assert.Equal(t, "redis", n.currentRow().Update.ImageName)
	assert.True(t, n.currentRow().Selected)
}

// The list has no border of its own, so beside the panel it runs the full
// height of the pane: its last line sits level with the panel's bottom border.
func TestListUsesTheFullPaneHeightBesideThePanel(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	for i := 0; i < 40; i++ {
		m = feed(t, m, updateEvent("a/compose.yml", fmt.Sprintf("img%02d", i), "1.0", "1.1", "minor"))
	}
	m = feed(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	require.Equal(t, sidebarBeside, m.sidebarPlacement())

	assert.Equal(t, 30-topChrome-m.bottomHeight(), m.listHeight())
	assert.Equal(t, m.listHeight(), m.fullPaneHeight())

	lines := strings.Split(plainText(m.View()), "\n")
	require.Len(t, lines, 30)
	last := lines[topChrome+m.listHeight()-1]
	assert.Contains(t, last, "img", "the last pane row holds a list line")
	assert.Contains(t, last, "╰", "level with the panel's bottom border")
	assert.Contains(t, lines[topChrome], "╭")

	// And the cursor can reach every line of it.
	m = feed(t, m, endKey())
	assert.Equal(t, 30, frameHeight(m.View()))
	assert.Contains(t, strings.Split(plainText(m.View()), "\n")[topChrome+m.listHeight()-1], "img39")
}

// When the footer is too narrow for every hint, the ones a user would try
// unprompted go first; ticking, applying and help stay.
func TestNarrowFooterKeepsTickApplyAndHelp(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m, updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"), issueEvent("a", "broken yaml"))
	m = feed(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})

	footer := footerText(m)
	assert.Contains(t, footer, "1 issue (i)")
	assert.Contains(t, footer, "space tick")
	assert.Contains(t, footer, "a apply  ? help")
	assert.NotContains(t, footer, "i issues", "the count on the left already names the key")

	// A long status message squeezes them further, and help is the last to go.
	m.setStatus(StatusInfo, strings.Repeat("a long status message ", 6))
	assert.Contains(t, footerText(m), "a apply  ? help")
	m.width = 60
	assert.Contains(t, footerText(m), "? help")
}

// tab walks the filter tabs and shift+tab walks them back, wrapping at both
// ends. It never opens the detail column: that is enter.
func TestTabWalksTheFilterTabs(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	tab, back := tea.KeyMsg{Type: tea.KeyTab}, tea.KeyMsg{Type: tea.KeyShiftTab}

	want := []Filter{FilterMajor, FilterMinor, FilterPatch, FilterDigest, FilterAll}
	for _, f := range want {
		m = feed(t, m, tab)
		assert.Equal(t, f, m.filter)
		assert.Equal(t, focusList, m.focus, "tab is not the way into the details")
	}

	m = feed(t, m, back)
	assert.Equal(t, FilterDigest, m.filter, "shift+tab wraps backwards from All")
	m = feed(t, m, back)
	assert.Equal(t, FilterPatch, m.filter)

	// The digits still jump straight there.
	m = feed(t, m, keyMsg("1"))
	assert.Equal(t, FilterAll, m.filter)
}

// The header says how its two settings are reached: a digit in front of every
// tab, the tab key beside them, and the strategy's key after its value.
func TestHeaderNamesTheKeysForTabsAndStrategy(t *testing.T) {
	t.Parallel()

	m := newTestModel()
	m = feed(t, m,
		updateEvent("a/compose.yml", "caddy", "2.7", "2.8", "minor"),
		updateEvent("a/compose.yml", "postgres", "15", "16", "major"),
	)

	for _, w := range []int{80, 120} {
		m.width = w
		lines := m.headerLines()
		require.Len(t, lines, topChrome)
		assert.True(t, strings.HasSuffix(plainText(lines[0]), "strategy: latest (s)"), plainText(lines[0]))
		tabs := plainText(lines[1])
		assert.Contains(t, tabs, "1 All 2   2 Major 1   3 Minor 1   4 Patch 0   5 Digest 0")
		assert.True(t, strings.HasSuffix(tabs, "tab ⇥ switch"), tabs)
		for _, l := range lines {
			assert.LessOrEqual(t, lipgloss.Width(l), w)
		}

		// The marker sits under the active tab's label, not under its digit.
		m = feed(t, m, tea.KeyMsg{Type: tea.KeyTab})
		lines = m.headerLines()
		from := strings.Index(plainText(lines[1]), "Major 1")
		rule := []rune(plainText(lines[2]))
		tabsRunes := []rune(plainText(lines[1])[:from])
		assert.Equal(t, "━━━━━━━", string(rule[len(tabsRunes):len(tabsRunes)+7]))
		assert.Equal(t, "─", string(rule[len(tabsRunes)-1]))
		m = feed(t, m, keyMsg("1"))
	}

	// Too narrow for both: the tabs stay, the hint goes.
	m.width = 60
	assert.NotContains(t, plainText(m.headerLines()[1]), "switch")
	assert.Contains(t, plainText(m.headerLines()[1]), "5 Digest 0")
}

// The detail column belongs to a row: when a key from inside it leaves the
// cursor on a file header, the keyboard goes back to the list with it.
func TestDetailFocusEndsWhenTheCursorLeavesTheRow(t *testing.T) {
	t.Parallel()

	m, _ := sidebarModel(t)
	m = feed(t, m, keyMsg("enter"))
	require.Equal(t, focusSide, m.focus)

	m = feed(t, m, homeKey())
	require.Nil(t, m.currentRow())
	assert.Equal(t, focusList, m.focus)
	assert.Contains(t, footerText(m), "space tick all")
}
