package cli

import (
	"context"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/perylemke/kaxa/internal/sandbox"
)

const listKeyProvider = "bare"

func listKeyModel(infos []sandbox.Info) listInteractiveModel {
	providers := map[string]sandbox.Provider{listKeyProvider: formBareProvider{name: listKeyProvider}}
	return newListInteractiveModel(context.Background(), providers, infos, listStart{})
}

func sendListKey(t *testing.T, m listInteractiveModel, k tea.KeyMsg) (listInteractiveModel, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(k)
	got, ok := next.(listInteractiveModel)
	if !ok {
		t.Fatalf("model type %T", next)
	}
	return got, cmd
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestListTableKeys(t *testing.T) {
	t.Parallel()
	infos := []sandbox.Info{
		{ID: fixturePery, Provider: listKeyProvider, Status: fixtureWarm},
		{ID: fixtureOther, Provider: listKeyProvider, Status: fixtureCold},
	}
	tests := []struct {
		name     string
		key      tea.KeyMsg
		wantMode int
		wantQuit bool
		wantRow  int
	}{
		{name: "q quits", key: tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}}, wantMode: listModeTable, wantQuit: true},
		{name: "ctrl+c quits", key: tea.KeyMsg{Type: tea.KeyCtrlC}, wantMode: listModeTable, wantQuit: true},
		{name: "down moves the cursor", key: tea.KeyMsg{Type: tea.KeyDown}, wantMode: listModeTable, wantRow: 1},
		{name: "enter starts loading the detail", key: tea.KeyMsg{Type: tea.KeyEnter}, wantMode: listModeDetailLoading},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m, cmd := sendListKey(t, listKeyModel(infos), tt.key)
			if m.mode != tt.wantMode || isQuit(cmd) != tt.wantQuit || m.table.Cursor() != tt.wantRow {
				t.Fatalf("mode=%v quit=%v row=%d; want %v %v %d", m.mode, isQuit(cmd), m.table.Cursor(), tt.wantMode, tt.wantQuit, tt.wantRow)
			}
			if tt.wantMode == listModeDetailLoading && cmd == nil {
				t.Fatal("enter returned no inspect command")
			}
		})
	}
}

func TestListDetailKeys(t *testing.T) {
	t.Parallel()
	infos := []sandbox.Info{{ID: fixturePery, Provider: listKeyProvider, Status: fixtureWarm}}
	detail := detailLoadedMsg{detail: sandbox.Detail{ID: fixturePery, Provider: listKeyProvider}}
	tests := []struct {
		name     string
		key      tea.KeyMsg
		wantQuit bool
		wantPost listPostAction
		wantMode int
	}{
		{name: "q quits", key: tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}}, wantQuit: true, wantMode: listModeDetail},
		{name: "ctrl+c quits", key: tea.KeyMsg{Type: tea.KeyCtrlC}, wantQuit: true, wantMode: listModeDetail},
		{name: "d requests destroy", key: tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}}, wantQuit: true, wantPost: listPostDestroy, wantMode: listModeDetail},
		{name: "unbound key stays", key: tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}}, wantMode: listModeDetail},
		{name: "esc returns to the table", key: tea.KeyMsg{Type: tea.KeyEscape}, wantMode: listModeTable},
		{name: "u is unsupported on a bare provider", key: tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}}, wantMode: listModeDetail},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := listKeyModel(infos).applyDetail(detail)
			m, cmd := sendListKey(t, m, tt.key)
			if m.mode != tt.wantMode || isQuit(cmd) != tt.wantQuit || m.postAction != tt.wantPost {
				t.Fatalf("mode=%v quit=%v post=%v; want %v %v %v", m.mode, isQuit(cmd), m.postAction, tt.wantMode, tt.wantQuit, tt.wantPost)
			}
		})
	}
}

func TestListLoadingIgnoresOtherKeys(t *testing.T) {
	t.Parallel()
	m := listKeyModel([]sandbox.Info{{ID: fixturePery, Provider: listKeyProvider}})
	m.mode = listModeDetailLoading
	m, cmd := sendListKey(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	if m.mode != listModeDetailLoading || cmd != nil {
		t.Fatalf("mode=%v cmd=%v", m.mode, cmd)
	}
}
