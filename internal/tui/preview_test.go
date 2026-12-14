package tui

import (
	"errors"
	"fmt"
	"os"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/p-arndt/compose-check-updates/internal/scanner"
)

// TestPreview prints whole frames so a change to the look can be read without
// a terminal. It only runs on request:
//
//	CCU_PREVIEW=1 go test -run TestPreview -v ./internal/tui/
//
// CCU_PREVIEW=color keeps the ANSI colours.
func TestPreview(t *testing.T) {
	mode := os.Getenv("CCU_PREVIEW")
	if mode == "" {
		t.Skip("set CCU_PREVIEW=1 to print preview frames")
	}
	if mode == "color" {
		lipgloss.SetColorProfile(termenv.ANSI256)
	} else {
		lipgloss.SetColorProfile(termenv.Ascii)
	}

	build := func(w, h int) Model {
		m := newTestModel()
		svc := func(ev scanEventMsg, path string, services ...string) scanEventMsg {
			ev.ev.Path, ev.ev.Update.FilePath = path, path
			ev.ev.Update.Services = services
			return ev
		}
		m = feed(t, m,
			tea.WindowSizeMsg{Width: w, Height: h},
			svc(levelEvent("traefik", "v2.9.3", "v2.9.10", "v2.11.14", "v3.1.7"), "proxy/compose.yaml", "traefik"),
			svc(levelEvent("caddy", "2.9.0", "2.9.1", "", ""), "proxy/compose.yaml", "whoami"),
			svc(levelEvent("grafana/grafana", "11.1.0", "11.1.4", "11.6.1", "12.0.2"), "monitoring/compose.yaml", "grafana"),
			svc(levelEvent("prom/prometheus", "v2.48.1", "", "v2.55.1", ""), "monitoring/compose.yaml", "prometheus"),
			svc(levelEvent("grafana/loki", "3.2.1", "3.2.4", "", ""), "monitoring/compose.yaml", "loki"),
			svc(levelEvent("postgres", "15.4", "15.10", "", "17.2"), "data/docker-compose.yml", "db"),
			svc(levelEvent("redis", "7.4.0", "7.4.2", "", ""), "data/docker-compose.yml", "cache"),
		)
		m.phase = phaseBrowsing
		m.total, m.checked = 3, 3
		// The cursor is where a session starts: on the first row.
		return m
	}

	show := func(name string, m Model) {
		fmt.Printf("\n===== %s (%dx%d) =====\n%s\n", name, m.width, m.height, m.View())
	}

	m := build(120, 30)
	end := tea.KeyMsg{Type: tea.KeyEnd}
	m = feed(t, m, end, keyMsg(" "), keyMsg("k"), keyMsg(" "), end)
	show("browse", m)
	show("start", build(120, 30))
	show("on a header", feed(t, m, keyMsg("k"), keyMsg("k")))
	show("details", feed(t, build(120, 30), keyMsg("enter"), keyMsg("j")))
	show("wide", feed(t, build(160, 40), keyMsg("j")))
	show("short, scrolled", feed(t, build(120, 14), tea.KeyMsg{Type: tea.KeyEnd}))
	show("folded", feed(t, foldAll(build(120, 30), true), keyMsg("j"), keyMsg("enter")))
	show("narrow", build(80, 24))
	show("narrow, on a header", feed(t, build(80, 24), keyMsg("k")))
	show("tiny", build(60, 12))
	show("major tab", feed(t, m, keyMsg("2")))
	show("review", feed(t, m, keyMsg("a")))

	issue := scanEventMsg{ev: scanner.Event{Kind: scanner.EventError, Path: "x", Err: errors.New("broken yaml in x/compose.yaml")}}
	show("help", feed(t, build(120, 30), keyMsg("?")))
	show("help, narrow", feed(t, build(80, 24), keyMsg("?")))
	show("help, with issues", feed(t, build(120, 30), issue, keyMsg("?")))
	show("help, tiny", feed(t, build(60, 12), keyMsg("?")))
	show("issues in the footer, narrow", feed(t, build(80, 24), issue))
	show("issues pane", feed(t, build(120, 30), issue, keyMsg("i")))
}
