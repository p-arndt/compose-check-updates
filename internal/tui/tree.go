package tui

import "strings"

// node is one group of the list: a compose file (or Dockerfile) and the header
// line that stands for it. The list is flat — one header per file, labelled with
// its whole path — because a nested directory tree costs a header line per level
// and says nothing a path does not.
type node struct {
	// key is the normalised file path and is what collapse state is keyed by, so
	// it stays stable across re-sorts.
	key string
	// label is what the header displays before the scan root is trimmed off it.
	label string
}

// pathSegments splits a compose file path into its segments. On Windows one walk
// can produce both separators, so normalising here keeps node keys stable. A
// leading separator joins the first segment, so an absolute path keeps its root.
func pathSegments(path string) []string {
	p := strings.ReplaceAll(path, "\\", "/")
	abs := strings.HasPrefix(p, "/")

	var segs []string
	for _, s := range strings.Split(p, "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	if abs && len(segs) > 0 {
		segs[0] = "/" + segs[0]
	}
	return segs
}

// buildTree turns compose file paths into the list's groups, plus lookups from a
// node key and from a raw (un-normalised) file path to the node index. Paths are
// expected in their final sorted order, which is the order the groups keep.
func buildTree(paths []string) (nodes []node, byKey map[string]int, byPath map[string]int) {
	byKey = make(map[string]int, len(paths))
	byPath = make(map[string]int, len(paths))
	for _, p := range paths {
		segs := pathSegments(p)
		if len(segs) == 0 {
			continue
		}
		key := strings.Join(segs, "/")
		idx, ok := byKey[key]
		if !ok {
			idx = len(nodes)
			nodes = append(nodes, node{key: key, label: key})
			byKey[key] = idx
		}
		byPath[p] = idx
	}
	return nodes, byKey, byPath
}

// fileNode is the node index a row entry belongs to, or -1 when the row's file
// is not in the current list (which only happens between a filter change and
// the rebuild that follows it).
func (m Model) fileNode(path string) int {
	if i, ok := m.nodeByFile[path]; ok {
		return i
	}
	return -1
}

// cursorNode is the node the cursor is in: the header's own node, or the file
// node owning the row it sits on. -1 when the list is empty.
func (m Model) cursorNode() int {
	e, ok := m.currentEntry()
	if !ok {
		return -1
	}
	if e.kind == entryHeader {
		return e.node
	}
	return m.fileNode(e.path)
}

// nodeRows is every row of a group, filter included: drawn from m.visible, so a
// key acting on a file acts on what it currently shows.
func (m Model) nodeRows(nodeIdx int) []int {
	out := []int{}
	if nodeIdx < 0 || nodeIdx >= len(m.nodes) {
		return out
	}
	for _, ri := range m.visible {
		if m.fileNode(m.rows[ri].FilePath()) == nodeIdx {
			out = append(out, ri)
		}
	}
	return out
}

// headerIndex is the entry index of a node's header line, or -1 when the node
// is not in the list.
func (m Model) headerIndex(nodeIdx int) int {
	for i, e := range m.entries {
		if e.kind == entryHeader && e.node == nodeIdx {
			return i
		}
	}
	return -1
}

// collapseGroup is ← on a header: fold the group the cursor is in. On one that
// is folded already there is nothing further out to step to, so it does nothing.
func (m *Model) collapseGroup() {
	n := m.cursorNode()
	if n < 0 {
		return
	}
	if key := m.nodes[n].key; !m.collapsed[key] {
		m.toggleGroup(key)
	}
}

// expandOrChild is the mirror image: unfold what the cursor is on, or step onto
// its first row. The step stays inside the group, so it never leaks into the
// next one.
func (m *Model) expandOrChild() {
	n := m.cursorNode()
	if n < 0 {
		return
	}

	if key := m.nodes[n].key; m.collapsed[key] {
		m.toggleGroup(key)
		return
	}
	if next := m.cursor + 1; next < len(m.entries) && m.entries[next].kind == entryRow &&
		m.fileNode(m.entries[next].path) == n {
		m.cursor = next
	}
	m.clampCursor()
	m.syncScroll()
}
