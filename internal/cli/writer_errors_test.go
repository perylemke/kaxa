package cli

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/perylemke/kaxa/internal/sandbox"
)

var errBrokenPipe = errors.New("broken pipe")

// brokenWriter fails every write after the first okWrites calls.
type brokenWriter struct {
	okWrites int
}

func (w *brokenWriter) Write(p []byte) (int, error) {
	if w.okWrites <= 0 {
		return 0, errBrokenPipe
	}
	w.okWrites--
	return len(p), nil
}

func TestWriteListPlainReportsWriterErrors(t *testing.T) {
	t.Parallel()
	infos := []sandbox.Info{{ID: fixturePery, Status: fixtureWarm, Provider: formProviderModal}}
	for _, okWrites := range []int{0, 1} {
		if err := writeListPlain(&brokenWriter{okWrites: okWrites}, infos); !errors.Is(err, errBrokenPipe) {
			t.Errorf("okWrites=%d: err = %v, want errBrokenPipe", okWrites, err)
		}
	}
}

func TestWriteListPlainOutput(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	infos := []sandbox.Info{{ID: fixturePery, Status: fixtureWarm, Provider: formProviderModal, Labels: []string{"a", "b"}}}
	if err := writeListPlain(&b, infos); err != nil {
		t.Fatal(err)
	}
	want := "name\tstatus\tprovider\tlabels\npery\twarm\tmodal\ta,b\n"
	if b.String() != want {
		t.Fatalf("got %q, want %q", b.String(), want)
	}
}

func TestWriteSnapshotsReportsWriterErrors(t *testing.T) {
	t.Parallel()
	snaps := []sandbox.Snapshot{{Provider: formProviderModal, Sandbox: fixturePery, ID: "s1", Comment: "c", CreatedAt: time.Unix(0, 0)}}
	if err := writeSnapshots(&brokenWriter{}, snaps); !errors.Is(err, errBrokenPipe) {
		t.Fatalf("err = %v", err)
	}
	var b strings.Builder
	if err := writeSnapshots(&b, snaps); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "1970-01-01T00:00:00Z") || !strings.Contains(b.String(), "s1") {
		t.Fatalf("output = %q", b.String())
	}
}

func TestConfirmActionReportsPromptWriteError(t *testing.T) {
	t.Parallel()
	ok, err := confirmAction(strings.NewReader("y\n"), &brokenWriter{}, "go?")
	if ok || !errors.Is(err, errBrokenPipe) {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestConfirmActionAnswers(t *testing.T) {
	t.Parallel()
	tests := map[string]bool{"y\n": true, "YES\n": true, "n\n": false, "\n": false, "": false, "maybe\n": false}
	for in, want := range tests {
		var out strings.Builder
		got, err := confirmAction(strings.NewReader(in), &out, "go?")
		if err != nil || got != want || !strings.Contains(out.String(), "go? [y/N]: ") {
			t.Errorf("input %q: got %v, %v, prompt %q; want %v", in, got, err, out.String(), want)
		}
	}
}
