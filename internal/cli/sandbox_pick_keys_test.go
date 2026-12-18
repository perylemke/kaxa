package cli

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/perylemke/kaxa/internal/sandbox"
)

func TestSandboxPickKeys(t *testing.T) {
	t.Parallel()
	infos := []sandbox.Info{{ID: fixturePery}, {ID: fixtureOther}}
	spec := sandboxActionSpec{verb: "restart", title: "Restart"}
	runes := func(r rune) tea.Msg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}} }

	tests := []struct {
		name          string
		infos         []sandbox.Info
		keys          []tea.Msg
		wantCursor    int
		wantSelected  sandbox.ID
		wantCancelled bool
	}{
		{name: "up at top stays", infos: infos, keys: []tea.Msg{tea.KeyMsg{Type: tea.KeyUp}}, wantCursor: 0},
		{name: "k at top stays", infos: infos, keys: []tea.Msg{runes('k')}, wantCursor: 0},
		{name: "down then up returns", infos: infos, keys: []tea.Msg{tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyUp}}, wantCursor: 0},
		{name: "j moves down once and clamps", infos: infos, keys: []tea.Msg{runes('j'), runes('j'), runes('j')}, wantCursor: 1},
		{name: "enter on an empty list cancels", keys: []tea.Msg{tea.KeyMsg{Type: tea.KeyEnter}}, wantCancelled: true},
		{name: "esc cancels", infos: infos, keys: []tea.Msg{tea.KeyMsg{Type: tea.KeyEscape}}, wantCancelled: true},
		{name: "ctrl+c cancels", infos: infos, keys: []tea.Msg{tea.KeyMsg{Type: tea.KeyCtrlC}}, wantCancelled: true},
		{name: "non key messages are ignored", infos: infos, keys: []tea.Msg{tea.WindowSizeMsg{Width: 10, Height: 10}}, wantCursor: 0},
		{name: "unbound key is ignored", infos: infos, keys: []tea.Msg{runes('x')}, wantCursor: 0},
		{name: "enter selects the highlighted row", infos: infos, keys: []tea.Msg{runes('j'), tea.KeyMsg{Type: tea.KeyEnter}}, wantCursor: 1, wantSelected: fixtureOther},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := newSandboxPickModel(spec, tt.infos)
			for _, k := range tt.keys {
				m = pressSandboxPick(t, m, k)
			}
			if m.cursor != tt.wantCursor || m.selected != tt.wantSelected || m.cancelled != tt.wantCancelled {
				t.Fatalf("cursor=%d selected=%q cancelled=%v; want %d %q %v",
					m.cursor, m.selected, m.cancelled, tt.wantCursor, tt.wantSelected, tt.wantCancelled)
			}
		})
	}
}

func TestSandboxPickInitHasNoCommand(t *testing.T) {
	t.Parallel()
	if cmd := newSandboxPickModel(sandboxActionSpec{}, nil).Init(); cmd != nil {
		t.Fatal("Init returned a command")
	}
}
