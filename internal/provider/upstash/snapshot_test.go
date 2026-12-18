package upstash

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/perylemke/kaxa/internal/sandbox"
	"github.com/perylemke/kaxa/internal/usererr"
)

const (
	snapPath    = "POST /v2/box/{id}/snapshots"
	snapListRte = "GET /v2/box/{id}/snapshots"
	snapDelRte  = "DELETE /v2/box/{id}/snapshots/{snap}"
	fromSnapRte = "POST /v2/box/from-snapshot"
	boxDelRte   = "DELETE /v2/box/{id}"
	copyName    = "copy"
)

func TestCapabilities(t *testing.T) {
	t.Parallel()
	p := New()
	if got := sandbox.CapabilitiesOf(p).SnapshotRestore; got != string(sandbox.RestoreNewSandbox) {
		t.Fatalf("SnapshotRestore = %q", got)
	}
	if _, ok := any(p).(sandbox.SnapshotCatalog); ok {
		t.Fatal("provider must not implement SnapshotCatalog")
	}
}

func TestSnapshot(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		comment  string
		lag      int
		final    string
		wantName string
		wantErr  string
	}{
		{name: "ok with comment", comment: " before upgrade ", lag: 2, final: snapReady, wantName: "before upgrade"},
		{name: "empty comment uses kaxa name", final: snapReady, wantName: "kaxa-"},
		{name: "invalid comment", comment: "bad\x00", final: snapReady, wantErr: "control character"},
		{name: "snapshot in error", final: "error", wantErr: "status \"error\""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, f := newTestProvider(t)
			seed(f, "box-1", devName, markerLabel)
			f.snapLag, f.snapFinal = tt.lag, tt.final
			snap, err := p.Snapshot(context.Background(), devName, tt.comment)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				if strings.Contains(err.Error(), testKey) {
					t.Fatal("key leaked")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := f.body(snapPath, 0)["name"].(string); !strings.HasPrefix(got, tt.wantName) {
				t.Fatalf("sent name = %q, want prefix %q", got, tt.wantName)
			}
			if snap.ID == "" || snap.Sandbox != devName || snap.Provider != ProviderName || !strings.HasPrefix(snap.Comment, tt.wantName) {
				t.Fatalf("got %+v", snap)
			}
		})
	}
}

func TestSnapshotFailures(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("sandbox not found", func(t *testing.T) {
		t.Parallel()
		p, _ := newTestProvider(t)
		if _, err := p.Snapshot(ctx, "ghost", ""); !errors.Is(err, ErrNotFound) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("create failure", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "box-1", devName, markerLabel)
		f.setFailure(snapPath, 500)
		if _, err := p.Snapshot(ctx, devName, ""); err == nil {
			t.Fatal("want error")
		}
	})
	t.Run("list failure while polling", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "box-1", devName, markerLabel)
		f.setFailure(snapListRte, 500)
		if _, err := p.Snapshot(ctx, devName, ""); err == nil {
			t.Fatal("want error")
		}
	})
	t.Run("snapshot never finishes", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "box-1", devName, markerLabel)
		f.snapLag = 1000
		p.readyTimeout = 30e6
		if _, err := p.Snapshot(ctx, devName, ""); err == nil || !strings.Contains(err.Error(), "still working") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("missing credentials", func(t *testing.T) {
		t.Parallel()
		if _, err := New().Snapshot(ctx, devName, ""); !errors.Is(err, sandbox.ErrNotConfigured) {
			t.Fatalf("got %v", err)
		}
		if _, err := New().ListSnapshots(ctx, devName); !errors.Is(err, sandbox.ErrNotConfigured) {
			t.Fatalf("got %v", err)
		}
		if err := New().DeleteSnapshot(ctx, devName, "s1"); !errors.Is(err, sandbox.ErrNotConfigured) {
			t.Fatalf("got %v", err)
		}
		if _, err := New().Restore(ctx, sandbox.RestoreRequest{Sandbox: devName, Snapshot: "s1", Target: "x"}); !errors.Is(err, sandbox.ErrNotConfigured) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestListSnapshots(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("lists only that box", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "box-1", devName, markerLabel)
		seed(f, "box-2", "other", markerLabel)
		f.seedSnap("box-1", "s1", "one")
		f.seedSnap("box-2", "s2", "two")
		f.mu.Lock()
		f.snaps["box-1"] = append(f.snaps["box-1"], &fakeSnap{ID: "s3", Name: "gone", BoxID: "box-1", Status: statusDeleted})
		f.mu.Unlock()
		got, err := p.ListSnapshots(ctx, devName)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].ID != "s1" || got[0].Comment != "one" || got[0].Sandbox != devName {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("not found", func(t *testing.T) {
		t.Parallel()
		p, _ := newTestProvider(t)
		if _, err := p.ListSnapshots(ctx, "ghost"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("api failure", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "box-1", devName, markerLabel)
		f.setFailure(snapListRte, 500)
		if _, err := p.ListSnapshots(ctx, devName); err == nil {
			t.Fatal("want error")
		}
	})
}

func TestDeleteSnapshot(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("deletes", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "box-1", devName, markerLabel)
		f.seedSnap("box-1", "s1", "one")
		if err := p.DeleteSnapshot(ctx, devName, "s1"); err != nil {
			t.Fatal(err)
		}
		if len(f.snaps["box-1"]) != 0 {
			t.Fatal("snapshot still there")
		}
	})
	t.Run("invalid id", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "box-1", devName, markerLabel)
		err := p.DeleteSnapshot(ctx, devName, "../x")
		if _, ok := errors.AsType[*usererr.Error](err); !ok {
			t.Fatalf("got %v", err)
		}
		if f.calls(snapDelRte) != 0 {
			t.Fatal("API was called")
		}
	})
	t.Run("snapshot not found", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "box-1", devName, markerLabel)
		if err := p.DeleteSnapshot(ctx, devName, "nope"); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("sandbox not found", func(t *testing.T) {
		t.Parallel()
		p, _ := newTestProvider(t)
		if err := p.DeleteSnapshot(ctx, "ghost", "s1"); !errors.Is(err, ErrNotFound) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("api failure hides key", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "box-1", devName, markerLabel)
		f.setFailure(snapDelRte, 500)
		err := p.DeleteSnapshot(ctx, devName, "s1")
		if err == nil || strings.Contains(err.Error(), testKey) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestRestore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	setup := func(t *testing.T) (*Provider, *fakeUpstash) {
		t.Helper()
		p, f := newTestProvider(t)
		seed(f, "box-1", devName, markerLabel, "team")
		f.mu.Lock()
		f.boxes["box-1"].Runtime = pythonRuntime
		f.mu.Unlock()
		f.seedSnap("box-1", "s1", "one")
		return p, f
	}
	tests := []struct {
		name    string
		req     sandbox.RestoreRequest
		prep    func(f *fakeUpstash)
		wantErr string
	}{
		{name: "without target", req: sandbox.RestoreRequest{Sandbox: devName, Snapshot: "s1"}, wantErr: "needs a target"},
		{name: "invalid target", req: sandbox.RestoreRequest{Sandbox: devName, Snapshot: "s1", Target: "Bad Name"}, wantErr: "invalid sandbox name"},
		{name: "invalid snapshot id", req: sandbox.RestoreRequest{Sandbox: devName, Snapshot: "../x", Target: copyName}, wantErr: "invalid snapshot id"},
		{
			name: "existing target", req: sandbox.RestoreRequest{Sandbox: devName, Snapshot: "s1", Target: "taken"},
			prep: func(f *fakeUpstash) { seed(f, "box-9", "taken", markerLabel) }, wantErr: "already exists",
		},
		{name: "source missing", req: sandbox.RestoreRequest{Sandbox: "ghost", Snapshot: "s1", Target: copyName}, wantErr: "not found"},
		{name: "snapshot missing", req: sandbox.RestoreRequest{Sandbox: devName, Snapshot: "zzz", Target: copyName}, wantErr: "snapshot \"zzz\" not found"},
		{
			name: "from-snapshot failure", req: sandbox.RestoreRequest{Sandbox: devName, Snapshot: "s1", Target: copyName},
			prep: func(f *fakeUpstash) { f.setFailure(fromSnapRte, 500) }, wantErr: "500",
		},
		{
			name: "new box in error", req: sandbox.RestoreRequest{Sandbox: devName, Snapshot: "s1", Target: copyName},
			prep: func(f *fakeUpstash) { f.newFinal = statusError }, wantErr: "status \"error\"",
		},
		{name: "ok", req: sandbox.RestoreRequest{Sandbox: devName, Snapshot: "s1", Target: copyName}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, f := setup(t)
			if tt.prep != nil {
				tt.prep(f)
			}
			id, err := p.Restore(ctx, tt.req)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				if strings.Contains(err.Error(), testKey) {
					t.Fatal("key leaked")
				}
				return
			}
			if err != nil || id != copyName {
				t.Fatalf("got %q, %v", id, err)
			}
			checkRestored(t, f)
		})
	}
}

func checkRestored(t *testing.T, f *fakeUpstash) {
	t.Helper()
	body := f.body(fromSnapRte, 0)
	if body["snapshot_id"] != "s1" || body["name"] != copyName || body["runtime"] != pythonRuntime || body["keep_alive"] != false {
		t.Fatalf("body = %v", body)
	}
	labels, _ := body["labels"].([]any)
	if len(labels) != 2 || labels[0] != markerLabel || labels[1] != "team" {
		t.Fatalf("labels = %v", labels)
	}
	if _, ok := f.boxes["box-1"]; !ok {
		t.Fatal("source was removed")
	}
}

func TestRestoreDiscardsBrokenBox(t *testing.T) {
	t.Parallel()
	p, f := newTestProvider(t)
	seed(f, "box-1", devName, markerLabel)
	f.seedSnap("box-1", "s1", "one")
	f.newFinal = statusError
	if _, err := p.Restore(context.Background(), sandbox.RestoreRequest{Sandbox: devName, Snapshot: "s1", Target: copyName}); err == nil {
		t.Fatal("want error")
	}
	if f.calls(boxDelRte) != 1 {
		t.Fatalf("delete calls = %d, want 1", f.calls(boxDelRte))
	}
}

func TestDestroyDeletesSnapshots(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("snapshots go before the box", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "box-1", devName, markerLabel)
		f.seedSnap("box-1", "s1", "one")
		f.seedSnap("box-1", "s2", "two")
		f.mu.Lock()
		f.snaps["box-1"] = append(f.snaps["box-1"], &fakeSnap{ID: "s3", BoxID: "box-1", Status: statusDeleted})
		f.mu.Unlock()
		if err := p.Destroy(ctx, devName); err != nil {
			t.Fatal(err)
		}
		if f.calls(snapDelRte) != 2 || len(f.boxes) != 0 {
			t.Fatalf("snapshot deletes = %d, boxes = %d", f.calls(snapDelRte), len(f.boxes))
		}
	})
	t.Run("snapshot delete failure keeps the box", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "box-1", devName, markerLabel)
		f.seedSnap("box-1", "s1", "one")
		f.setFailure(snapDelRte, 500)
		err := p.Destroy(ctx, devName)
		if err == nil || strings.Contains(err.Error(), testKey) {
			t.Fatalf("got %v", err)
		}
		if f.calls(boxDelRte) != 0 || len(f.boxes) != 1 {
			t.Fatal("box was deleted")
		}
	})
	t.Run("snapshot list failure keeps the box", func(t *testing.T) {
		t.Parallel()
		p, f := newTestProvider(t)
		seed(f, "box-1", devName, markerLabel)
		f.setFailure(snapListRte, 500)
		if err := p.Destroy(ctx, devName); err == nil || f.calls(boxDelRte) != 0 {
			t.Fatalf("got %v", err)
		}
	})
}
