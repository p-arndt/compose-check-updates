package tui

import (
	"context"

	"github.com/charmbracelet/bubbles/spinner"

	"github.com/p-arndt/compose-check-updates/internal/check"
	"github.com/p-arndt/compose-check-updates/internal/config"
	"github.com/p-arndt/compose-check-updates/internal/policy"
	"github.com/p-arndt/compose-check-updates/internal/scanner"
)

// phase is the stage of the session. It walks forward, with one exception:
// declining the restart prompt returns to browsing so more updates can follow.
type phase int

const (
	phaseScanning phase = iota
	phaseBrowsing
	phaseReview // the sheet listing what `a` is about to write
	phaseApplying
	phaseRestartPrompt
	phaseRestarting
	phaseDone
)

// applyConcurrency bounds how many Update() calls are in flight. They serialise
// on a mutex inside internal anyway, so a high number would only pile up
// goroutines waiting for the lock.
const applyConcurrency = 4

// Model is the whole state of the TUI: the scan it is running, the rows that
// came back, and what the user has done to them. Bubble Tea copies it on every
// message, so it holds no state a copy would share by accident.
type Model struct {
	opts  scanner.Options
	theme Theme
	keys  KeyMap

	phase   phase
	spinner spinner.Model

	// ctx is cancelled on quit so a scan still hitting registries stops instead
	// of writing into a channel nobody reads any more.
	ctx    context.Context
	cancel context.CancelFunc
	events <-chan scanner.Event
	// floatingEvents is the second, much smaller scan: the digests behind the
	// floating tags, fetched only once the user asks to see them.
	floatingEvents <-chan scanner.Event

	rows    []Row
	visible []int   // indices into rows that pass the current filter
	entries []entry // what the cursor walks: file headers plus the rows they show
	cursor  int     // index into entries — headers are navigable too
	// touched records that the user has pressed a key or turned the wheel. Until
	// then the cursor is the program's to place, and it is kept on the first row
	// while the scan streams rows in above and below it.
	touched bool
	// lines is what the list draws: an entry index per display line, or
	// lineBlank for the empty line that sets one file's group apart from the
	// next. Scrolling counts these lines, the cursor counts entries.
	lines  []int
	offset int // first display line rendered, for scrolling
	filter Filter
	// showFloating is whether the floating-tag rows — a "latest" offered the
	// digest it resolves to — are listed. Named for the tag, not for the pin, so
	// it cannot be confused with Row.Pin, which is the saved cap.
	showFloating bool
	// floatingResolved records that the digests behind the floating tags have been
	// fetched, which the ordinary scan only does when the setting was on. Listing
	// them otherwise has to go and get them first, once.
	floatingResolved bool
	// nodes is the files the headers are drawn from, one group each, rebuilt
	// alongside entries because a filter change can remove a whole file from it.
	nodes []node
	// nodeByKey and nodeByFile index nodes for the two lookups the list does on
	// every keystroke: by node key (headers) and by raw compose file path (rows,
	// which carry the scanner's path rather than the normalised key).
	nodeByKey  map[string]int
	nodeByFile map[string]int
	// collapsed folds a file's rows away, keyed by node key rather than by
	// index so it survives the re-sorts a streaming scan causes. Display-only: a
	// folded row keeps its selection and is still applied.
	collapsed map[string]bool
	// target is the level every row is pointed at unless the user has moved that
	// row individually. Filter hides rows; target changes what gets written.
	target Target

	// pins are the caps already recorded on disk, one Config per scope rather
	// than merged: a pin is toggled inside the scope the user picked, so clearing
	// a project cap must not be blocked by a global file saying the same thing.
	pins map[pinScope]config.Config

	// setCap writes a pin; a field rather than a direct config call so a test can
	// observe writes. An empty level means "remove the cap for this image".
	setCap func(scope pinScope, image string, max policy.Level) error

	// setVersioning writes the scheme an image's tags are read under, for the same
	// reason and in the same shape as setCap. An empty scheme means "let this
	// image take the run's default again".
	setVersioning func(scope pinScope, image string, versioning policy.Versioning) error

	// focus is which half of the frame the keyboard is talking to. The list holds
	// it by default, so every reflex key keeps its old meaning.
	focus focusArea

	// reviewCursor is the highlighted change on the review sheet.
	reviewCursor int

	// sideField is the sidebar's own cursor, meaningful only while focus is
	// focusSide.
	sideField sideField

	// logs captures slog output for the lifetime of the program. The scan logs
	// from many goroutines and the default handler writes to the terminal, which
	// would paint over the alt screen; see run.go.
	logs *logCapture

	total   int // compose files discovered
	checked int // compose files finished, successfully or not

	scanErrs []error

	showHelp bool

	// The issues pane browses scanErrs in full. It keeps its own cursor, so
	// returning to the list lands where the user left it.
	showIssues  bool
	issueCursor int
	issueOffset int

	// fetchNotes lists a repository's releases; nil means notes are not offered
	// in this session. notes caches every answer by source URL for the session,
	// so two rows of one repository cost one request.
	fetchNotes notesFetcher
	notes      map[string]notesEntry
	// The notes pane scrolls by rendered line; notesRendered keeps the last
	// render so View need not run glamour on every keypress.
	showNotes     bool
	notesOffset   int
	notesRendered *notesRenderCache
	// notesDark picks glamour's style. Decided once before the program starts:
	// asking the terminal for its background from inside the alt screen races
	// Bubble Tea for the reply on stdin.
	notesDark bool

	width  int
	height int

	statusKind StatusKind
	statusText string

	// applyQueue holds row keys not yet started; applyActive counts in-flight
	// Update() calls. Together they give bounded concurrency without a
	// semaphore that would have to live outside the update loop.
	applyQueue  []string
	applyActive int

	// restartTargets is filled when the user answers yes to the restart prompt
	// and is consumed by Run after the alt screen is gone — docker writes
	// straight to stdout and would otherwise paint over the UI.
	restartTargets []check.Update

	err error
}

// NewModel builds the model a run starts from: the scan is already described by
// opts, but not yet started — Init sends it off, so a caller can construct a
// model in a test without reaching the network.
func NewModel(opts scanner.Options) Model {
	ctx, cancel := context.WithCancel(context.Background())

	theme := DefaultTheme()
	sp := spinner.New()
	sp.Spinner = spinner.Dot

	return Model{
		opts:          opts,
		setCap:        writeCap(opts.Root),
		setVersioning: writeVersioning(opts.Root),
		pins:          make(map[pinScope]config.Config),
		theme:         theme,
		keys:          DefaultKeyMap(),
		phase:         phaseScanning,
		spinner:       sp,
		ctx:           ctx,
		cancel:        cancel,
		filter:        FilterAll,
		// The scan resolved them only if it was asked to, which is the same
		// condition under which they are listed to begin with.
		showFloating:     opts.Policies.PinFloating,
		floatingResolved: opts.Policies.PinFloating,
		collapsed:        make(map[string]bool),
		fetchNotes:       newNotesFetcher(opts),
		notes:            make(map[string]notesEntry),
		notesRendered:    &notesRenderCache{},
		notesDark:        true,
		// The highest available version is what a fresh session offers.
		target: TargetMajor,
		width:  80,
		height: 24,
	}
}

// WithPins attaches the caps already on disk, so the list can mark a pinned
// image and `p` can tell setting one from clearing it.
func (m Model) WithPins(project, global config.Config) Model {
	m.pins = map[pinScope]config.Config{pinProject: project, pinGlobal: global}
	m.refreshPins()
	return m
}

// WithLogCapture attaches the handler whose records the status line surfaces.
func (m Model) WithLogCapture(c *logCapture) Model {
	m.logs = c
	return m
}

// headerKeyPrefix marks a tree header's cursor identity. A rowKey always starts
// with a file path, so this byte cannot collide with one.
const headerKeyPrefix = "\x01"

func (m *Model) setStatus(kind StatusKind, text string) {
	m.statusKind = kind
	m.statusText = text
}
