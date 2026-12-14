package tui

import "slices"

// stepFilter and stepTarget are the cycles tab and the strategy key walk.
func stepFilter(f Filter, delta int) Filter {
	return Filter(stepIndex(len(headerTabOrder), int(f), delta))
}

func stepTarget(t Target, delta int) Target {
	return targetOrder[stepIndex(len(targetOrder), max(slices.Index(targetOrder, t), 0), delta)]
}

// stepIndex moves cur by delta inside [0, n), wrapping at both ends. It is the
// one modular step every cycling value in the UI goes through.
func stepIndex(n, cur, delta int) int { return ((cur+delta)%n + n) % n }
