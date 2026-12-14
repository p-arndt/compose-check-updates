package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/key"
)

// KeyMap is the single source of truth for the bindings. Help text is rendered
// from the same values, so a rebinding cannot silently leave the footer lying.
//
// The set is deliberately small: the list is driven by the arrows, space, enter
// and a handful of letters, and nothing here needs the help dialog to be found.
// A key added to this struct has to be added to the test that pins the set.
type KeyMap struct {
	Up       key.Binding
	Down     key.Binding
	PageUp   key.Binding
	PageDown key.Binding
	Home     key.Binding
	End      key.Binding
	// Toggle ticks a row; on a file header it ticks or clears the whole file.
	Toggle key.Binding
	// Details opens the detail column on a row and folds a header.
	Details key.Binding
	// Left and Right pick the smaller or newer version on a row, fold and unfold
	// a header, and change the focused field in the detail column.
	Left  key.Binding
	Right key.Binding
	// FilterTab jumps straight to a filter tab: 1 all, 2 major, 3 minor, 4 patch, 5 digest.
	// FilterNext and FilterPrev walk the tabs, wrapping at both ends; tab is the
	// key the header names, because it needs no number to be read off first.
	FilterTab  key.Binding
	FilterNext key.Binding
	FilterPrev key.Binding
	// Target cycles the strategy every row is pointed at.
	Target key.Binding
	// Floating lists or hides the floating-tag rows, resolving their digests the
	// first time they are asked for.
	Floating key.Binding
	// Issues opens the pane listing every skipped image and unreadable file.
	Issues key.Binding
	// Notes opens the release notes of the row under the cursor. NotesClose
	// leaves the pane the way a pager is left; NotesTop/NotesBottom are the
	// pager's g and G, which the list has no use for.
	Notes       key.Binding
	NotesClose  key.Binding
	NotesTop    key.Binding
	NotesBottom key.Binding
	// Apply opens the review sheet for the ticked rows. It is not on enter: a
	// reflex key must not rewrite compose files.
	Apply key.Binding
	// Back is esc, which everywhere means "back" and never "quit".
	Back key.Binding
	Help key.Binding
	Quit key.Binding
	Yes  key.Binding
	No   key.Binding
}

// DefaultKeyMap is the one place every binding is spelled out, so the help
// dialog and the handlers can never drift apart: both read this map.
func DefaultKeyMap() KeyMap {
	return KeyMap{
		Up:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑", "up")),
		Down:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓", "down")),
		PageUp:   key.NewBinding(key.WithKeys("pgup"), key.WithHelp("pgup", "page up")),
		PageDown: key.NewBinding(key.WithKeys("pgdown"), key.WithHelp("pgdn", "page down")),
		Home:     key.NewBinding(key.WithKeys("home"), key.WithHelp("home", "first")),
		End:      key.NewBinding(key.WithKeys("end"), key.WithHelp("end", "last")),

		Toggle:  key.NewBinding(key.WithKeys(" "), key.WithHelp("space", "tick")),
		Details: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "details")),
		Left:    key.NewBinding(key.WithKeys("left", "h"), key.WithHelp("←", "smaller version / fold")),
		Right:   key.NewBinding(key.WithKeys("right", "l"), key.WithHelp("→", "newer version / unfold")),

		FilterTab:  key.NewBinding(key.WithKeys("1", "2", "3", "4", "5"), key.WithHelp("1-5", "show level")),
		FilterNext: key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next level")),
		FilterPrev: key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("shift+tab", "previous level")),
		Target:     key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "strategy")),
		Floating:   key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "floating tags")),
		Issues:     key.NewBinding(key.WithKeys("i"), key.WithHelp("i", "issues")),

		Notes:       key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "release notes")),
		NotesClose:  key.NewBinding(key.WithKeys("esc", "q", "r"), key.WithHelp("esc", "back")),
		NotesTop:    key.NewBinding(key.WithKeys("g", "home"), key.WithHelp("g", "top")),
		NotesBottom: key.NewBinding(key.WithKeys("G", "end"), key.WithHelp("G", "bottom")),

		Apply: key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "apply")),

		Back: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
		Help: key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		// esc is deliberately absent: it means "back" everywhere, never "quit".
		Quit: key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
		Yes:  key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "yes")),
		No:   key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "no")),
	}
}

// hint is a footer entry: a key label and two or three words. It is a binding
// so the footer renders it like any other, but its text is the footer's own —
// "tick all" on a header, "version" for the arrow pair — where the binding's
// help has to cover every place the key works.
func hint(desc string, bs ...key.Binding) key.Binding {
	return key.NewBinding(key.WithHelp(joinKeys("", bs...), desc))
}

// joinKeys strings the help keys of several bindings together: "↑↓" with no
// separator, "pgup pgdn home end" with a space.
func joinKeys(sep string, bs ...key.Binding) string {
	keys := make([]string, 0, len(bs))
	for _, b := range bs {
		if k := b.Help().Key; k != "" {
			keys = append(keys, k)
		}
	}
	return strings.Join(keys, sep)
}

// The hint sets below back the always-on footer. They are per context so it
// never advertises a key the current one throws away, and short enough to be
// read at a glance: the footer is what makes the help dialog optional.

// ListHints are the keys for the list, depending on what the cursor is on.
// apply is left out while rows are still streaming in — a works, but offering
// it mid-scan invites committing a half-finished list. issues is only named
// when there are any, and goes last: the footer's left half already counts them.
func (k KeyMap) ListHints(onHeader, folded, apply, issues bool) []key.Binding {
	hints, _ := k.listHints(onHeader, folded, apply, issues)
	return hints
}

// listHints is ListHints plus the order the footer gives the hints up in when
// they do not all fit, first to go first. The order on screen is the order of
// use; the order of giving way is the reverse of what a user cannot guess:
// issues is already counted on the left, the arrows and enter are tried
// unprompted, and ticking, applying and help are what has to stay — help the
// longest, because it is the way to all the others.
func (k KeyMap) listHints(onHeader, folded, apply, issues bool) (hints []key.Binding, drop []int) {
	var early, late []int
	add := func(b key.Binding, to *[]int) {
		*to = append(*to, len(hints))
		hints = append(hints, b)
	}

	if onHeader {
		fold := "fold"
		if folded {
			fold = "unfold"
		}
		add(hint("tick all", k.Toggle), &late)
		add(hint(fold, k.Details), &early)
	} else {
		add(hint("tick", k.Toggle), &late)
		add(hint("version", k.Left, k.Right), &early)
		add(hint("details", k.Details), &early)
	}
	if apply {
		add(k.Apply, &late)
	}
	add(k.Help, &late)
	if issues {
		add(k.Issues, &drop)
	}

	for i := len(early) - 1; i >= 0; i-- {
		drop = append(drop, early[i])
	}
	return hints, append(drop, late...)
}

// EmptyHints are what an empty list can still offer.
func (k KeyMap) EmptyHints() []key.Binding { return []key.Binding{k.Help, k.Quit} }

// SideHints are the keys the detail column reads while it has the focus.
func (k KeyMap) SideHints() []key.Binding {
	return []key.Binding{hint("field", k.Up, k.Down), hint("change", k.Left, k.Right), k.Back}
}

// ReviewHints are the keys the review sheet reads.
func (k KeyMap) ReviewHints() []key.Binding {
	return []key.Binding{hint("untick", k.Toggle), hint("write", k.Details), k.Back}
}

// IssueHints are the keys the issues pane reads.
func (k KeyMap) IssueHints() []key.Binding {
	return []key.Binding{hint("move", k.Up, k.Down), k.Back, k.Quit}
}

// NotesHints are the keys the release notes pane reads. Quit is not offered:
// q only closes the pane there.
func (k KeyMap) NotesHints() []key.Binding {
	return []key.Binding{hint("scroll", k.Up, k.Down), hint("top / bottom", k.NotesTop, k.NotesBottom), k.NotesClose}
}

// ApplyHints: the apply phase ignores every key but quit.
func (k KeyMap) ApplyHints() []key.Binding { return []key.Binding{k.Quit} }

// HelpHints is the way out of the help dialog. q is not offered as quit there:
// it only closes the dialog.
func (k KeyMap) HelpHints() []key.Binding { return []key.Binding{hint("close", k.Help), k.Back} }

// RestartHints are the only answers the restart question accepts.
func (k KeyMap) RestartHints() []key.Binding { return []key.Binding{k.Yes, k.No, k.Quit} }

// HelpEntry is one cell of the help dialog: the keys, and what they do. It is
// built from the bindings rather than written out, so a rebinding still cannot
// leave the dialog naming a key that does nothing.
type HelpEntry struct {
	Keys string
	Desc string
}

// helpEntry merges one or more bindings that are one idea — ↑ and ↓, say — into
// one cell, with a description short enough for the grid.
func helpEntry(desc, sep string, bs ...key.Binding) HelpEntry {
	return HelpEntry{Keys: joinKeys(sep, bs...), Desc: desc}
}

// HelpEntries is what `?` shows: the whole working set, in pairs — the dialog
// lays them out two to a line. It is one short panel on purpose. `i` only
// appears when the scan logged issues; its cell names `?` otherwise, so the
// grid never has a hole.
func (k KeyMap) HelpEntries(issues bool) []HelpEntry {
	last := helpEntry("help", "", k.Help)
	if issues {
		last = helpEntry("issues", "", k.Issues)
	}
	return []HelpEntry{
		helpEntry("move", "", k.Up, k.Down), helpEntry("tick (on a file: all)", "", k.Toggle),
		helpEntry("version / fold", "", k.Left, k.Right), helpEntry("details / fold", "", k.Details),
		helpEntry("show level", " / ", k.FilterNext, k.FilterTab), helpEntry("strategy", "", k.Target),
		helpEntry("review & apply", "", k.Apply), helpEntry("floating tags", "", k.Floating),
		helpEntry("release notes", "", k.Notes), last,
		helpEntry("back", "", k.Back), helpEntry("quit", "", k.Quit),
	}
}

// HelpJump is the one line under the grid: the paging keys work, but nobody has
// to know them, so they share a line instead of taking four.
func (k KeyMap) HelpJump() HelpEntry {
	return helpEntry("jump", " ", k.PageUp, k.PageDown, k.Home, k.End)
}
