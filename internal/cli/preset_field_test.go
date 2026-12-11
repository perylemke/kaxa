package cli

import (
	"bytes"
	"strings"
	"testing"

	"charm.land/huh/v2"
)

func newPresetFieldForTest(show func(*createFormResult) bool, result *createFormResult) (*presetField, *string) {
	val := ""
	inner := huh.NewInput().Key("preset-key").Title("cpu").Value(&val)
	return &presetField{result: result, inner: inner, show: show}, &val
}

func TestPresetFieldVisibility(t *testing.T) {
	t.Parallel()
	hide := func(*createFormResult) bool { return false }
	showOnModal := func(r *createFormResult) bool { return r.Provider == formProviderModal }

	tests := []struct {
		name string
		show func(*createFormResult) bool
		res  *createFormResult
		want bool
	}{
		{name: "nil predicate shows", show: nil, res: &createFormResult{}, want: true},
		{name: "nil result shows", show: hide, res: nil, want: true},
		{name: "predicate false hides", show: hide, res: &createFormResult{}, want: false},
		{name: "predicate follows the provider", show: showOnModal, res: &createFormResult{Provider: formProviderModal}, want: true},
		{name: "predicate other provider hides", show: showOnModal, res: &createFormResult{Provider: spritesProviderName}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f, _ := newPresetFieldForTest(tt.show, tt.res)
			if got := f.visible(); got != tt.want {
				t.Fatalf("visible() = %v, want %v", got, tt.want)
			}
			if got := f.Skip(); got == tt.want {
				t.Fatalf("Skip() = %v with visible %v", got, tt.want)
			}
			if !tt.want && f.View() != "" {
				t.Fatalf("hidden field rendered %q", f.View())
			}
		})
	}
}

func TestPresetFieldSeparatorPrefix(t *testing.T) {
	t.Parallel()
	f, _ := newPresetFieldForTest(nil, nil)
	if got := f.viewSeparatorPrefix(); got != "" {
		t.Fatalf("first field prefix = %q", got)
	}
	f.WithPosition(huh.FieldPosition{Field: 1, FirstField: 0, LastField: 2})
	if got := f.viewSeparatorPrefix(); got != "\n\n" {
		t.Fatalf("later field prefix = %q", got)
	}
	if !strings.HasPrefix(f.View(), "\n\n") {
		t.Fatalf("View lacks the separator: %q", f.View())
	}
}

func TestPresetFieldHiddenRunsAreNoOps(t *testing.T) {
	t.Parallel()
	f, _ := newPresetFieldForTest(func(*createFormResult) bool { return false }, &createFormResult{})
	if err := f.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	out := new(bytes.Buffer)
	if err := f.RunAccessible(out, strings.NewReader("x\n")); err != nil || out.Len() != 0 {
		t.Fatalf("RunAccessible wrote %q, err %v", out.String(), err)
	}
}

func TestPresetFieldVisibleRunAccessibleWritesValue(t *testing.T) {
	t.Parallel()
	f, val := newPresetFieldForTest(nil, nil)
	if err := f.RunAccessible(new(bytes.Buffer), strings.NewReader("2\n")); err != nil {
		t.Fatalf("RunAccessible: %v", err)
	}
	if *val != "2" {
		t.Fatalf("value = %q, want 2", *val)
	}
}

func TestPresetFieldDelegatesToInner(t *testing.T) {
	t.Parallel()
	f, _ := newPresetFieldForTest(nil, nil)
	var field huh.Field = f
	field = field.WithTheme(huh.ThemeFunc(huh.ThemeCharm)).
		WithKeyMap(huh.NewDefaultKeyMap()).
		WithWidth(40).
		WithHeight(10)
	if field.GetKey() != "preset-key" {
		t.Fatalf("GetKey = %q", field.GetKey())
	}
	if v, ok := field.GetValue().(string); !ok || v != "" {
		t.Fatalf("GetValue = %#v", field.GetValue())
	}
	if f.Error() != nil {
		t.Fatalf("Error = %v", f.Error())
	}
	binds := f.KeyBinds()
	last := binds[len(binds)-1].Keys()
	if len(last) == 0 || last[len(last)-1] != "ctrl+c" {
		t.Fatalf("last binding = %v", last)
	}
	_ = f.Focus()
	_ = f.Blur()
	if f.Zoom() {
		t.Fatal("an input field must not zoom")
	}
}
