package upstash

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/perylemke/kaxa/internal/sandbox"
	"github.com/perylemke/kaxa/internal/usererr"
)

const snapshotNamePrefix = "kaxa-"

// RestoreMode reports that Upstash restores a snapshot into a new Box and
// keeps the source.
func (p *Provider) RestoreMode() sandbox.RestoreMode { return sandbox.RestoreNewSandbox }

// Snapshot saves the filesystem of the Box. The comment becomes the snapshot
// name; without one the name is kaxa-<unix time>.
func (p *Provider) Snapshot(ctx context.Context, id sandbox.ID, comment string) (sandbox.Snapshot, error) {
	if err := sandbox.ValidateSnapshotComment(comment); err != nil {
		return sandbox.Snapshot{}, usererr.Wrap(err, err.Error(), "shorten the comment and remove control characters")
	}
	api, secrets, err := p.clients()
	if err != nil {
		return sandbox.Snapshot{}, err
	}
	b, err := findByName(ctx, api, string(id))
	if err != nil {
		return sandbox.Snapshot{}, userErr(err, string(id), secrets...)
	}
	name := strings.TrimSpace(comment)
	if name == "" {
		name = snapshotNamePrefix + strconv.FormatInt(time.Now().Unix(), 10)
	}
	snap, err := api.CreateSnapshot(ctx, b.ID, name)
	if err != nil {
		return sandbox.Snapshot{}, userErr(err, string(id), secrets...)
	}
	snap, err = p.waitSnapshot(ctx, api, b.ID, snap)
	if err != nil {
		return sandbox.Snapshot{}, userErr(err, string(id), secrets...)
	}
	return toSnapshot(snap, id), nil
}

// waitSnapshot polls the Box's snapshots until snap leaves "creating".
func (p *Provider) waitSnapshot(ctx context.Context, api apiClient, boxID string, snap BoxSnapshot) (BoxSnapshot, error) {
	p.mu.Lock()
	limit, delay := p.readyTimeout, p.readyInterval
	p.mu.Unlock()
	if limit <= 0 {
		limit = defaultReadyTimeout
	}
	if delay <= 0 {
		delay = defaultReadyStart
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	for {
		snaps, err := api.ListSnapshots(ctx, boxID)
		if err != nil {
			return BoxSnapshot{}, err
		}
		i := slices.IndexFunc(snaps, func(s BoxSnapshot) bool { return s.ID == snap.ID })
		if i < 0 {
			return BoxSnapshot{}, fmt.Errorf("upstash: snapshot %s is gone: %w", snap.ID, ErrNotFound)
		}
		switch snaps[i].Status {
		case statusCreating:
		case statusError, statusDeleted:
			return BoxSnapshot{}, fmt.Errorf("upstash: snapshot %s is in status %q", snap.ID, snaps[i].Status)
		default:
			return snaps[i], nil
		}
		select {
		case <-ctx.Done():
			return BoxSnapshot{}, fmt.Errorf("upstash: snapshot %s is still creating: %w", snap.ID, ctx.Err())
		case <-time.After(delay):
		}
		delay = min(delay*3/2, readyBackoffCap)
	}
}

// ListSnapshots returns the snapshots of one Box, newest first.
func (p *Provider) ListSnapshots(ctx context.Context, id sandbox.ID) ([]sandbox.Snapshot, error) {
	api, secrets, err := p.clients()
	if err != nil {
		return nil, err
	}
	b, err := findByName(ctx, api, string(id))
	if err != nil {
		return nil, userErr(err, string(id), secrets...)
	}
	snaps, err := api.ListSnapshots(ctx, b.ID)
	if err != nil {
		return nil, userErr(err, string(id), secrets...)
	}
	out := make([]sandbox.Snapshot, 0, len(snaps))
	for _, s := range snaps {
		if s.Status == statusDeleted {
			continue
		}
		out = append(out, toSnapshot(s, id))
	}
	slices.SortStableFunc(out, func(a, b sandbox.Snapshot) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}

// DeleteSnapshot removes one snapshot of the Box.
func (p *Provider) DeleteSnapshot(ctx context.Context, id sandbox.ID, snap sandbox.SnapshotID) error {
	if !sandbox.ValidSnapshotID(snap) {
		return invalidSnapshotID(snap)
	}
	api, secrets, err := p.clients()
	if err != nil {
		return err
	}
	b, err := findByName(ctx, api, string(id))
	if err != nil {
		return userErr(err, string(id), secrets...)
	}
	if err := api.DeleteSnapshot(ctx, b.ID, string(snap)); err != nil {
		return snapshotErr(err, snap, secrets)
	}
	return nil
}

// Restore creates a new Box named req.Target from a snapshot of req.Sandbox.
// The new Box keeps the source's labels and runtime; the source stays.
func (p *Provider) Restore(ctx context.Context, req sandbox.RestoreRequest) (sandbox.ID, error) {
	if req.Target == "" {
		return "", usererr.New(
			"upstash restores into a new sandbox and needs a target name",
			"pass the name of the new sandbox as the target",
		)
	}
	if err := validateName(string(req.Target)); err != nil {
		return "", err
	}
	if !sandbox.ValidSnapshotID(req.Snapshot) {
		return "", invalidSnapshotID(req.Snapshot)
	}
	api, secrets, err := p.clients()
	if err != nil {
		return "", err
	}
	target := string(req.Target)
	if _, err := findByName(ctx, api, target); err == nil {
		return "", userErr(ErrAlreadyExists, target, secrets...)
	} else if !errors.Is(err, ErrNotFound) {
		return "", userErr(err, target, secrets...)
	}
	src, err := findByName(ctx, api, string(req.Sandbox))
	if err != nil {
		return "", userErr(err, string(req.Sandbox), secrets...)
	}
	if err := requireSnapshot(ctx, api, src.ID, req.Snapshot); err != nil {
		return "", snapshotErr(err, req.Snapshot, secrets)
	}
	labels := publicLabels(src.Labels)
	box, err := api.CreateFromSnapshot(ctx, string(req.Snapshot), CreateParams{
		Name: target, Labels: append([]string{markerLabel}, labels...), Runtime: src.Runtime,
	})
	if err != nil {
		return "", userErr(err, target, secrets...)
	}
	if _, err := p.waitReady(ctx, box.ID); err != nil {
		discard(api, box.ID, err)
		return "", userErr(err, target, secrets...)
	}
	return req.Target, nil
}

// requireSnapshot fails with ErrNotFound unless snap belongs to the Box.
func requireSnapshot(ctx context.Context, api apiClient, boxID string, snap sandbox.SnapshotID) error {
	snaps, err := api.ListSnapshots(ctx, boxID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(snaps, func(s BoxSnapshot) bool { return s.ID == string(snap) && s.Status != statusDeleted }) {
		return ErrNotFound
	}
	return nil
}

func toSnapshot(s BoxSnapshot, id sandbox.ID) sandbox.Snapshot {
	return sandbox.Snapshot{
		ID: sandbox.SnapshotID(s.ID), Sandbox: id, Provider: ProviderName, Comment: s.Name, CreatedAt: s.CreatedAt,
	}
}

func invalidSnapshotID(id sandbox.SnapshotID) error {
	return usererr.New(
		fmt.Sprintf("invalid snapshot id %q", id),
		"use the id shown by the snapshot list command",
	)
}

func snapshotErr(err error, id sandbox.SnapshotID, secrets []string) error {
	if errors.Is(err, ErrNotFound) {
		return usererr.New(
			fmt.Sprintf("snapshot %q not found", id),
			"run kaxa snapshot list to see the ids",
		)
	}
	return userErr(err, string(id), secrets...)
}
