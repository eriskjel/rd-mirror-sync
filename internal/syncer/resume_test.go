package syncer

import (
	"context"
	"errors"
	"testing"
	"time"

	"rdmirrorsync/internal/rdapi"
)

// statefulAPI keeps destination state between runs, so a torrent whose file
// selection failed shows up as waiting_files_selection on the next listing.
type statefulAPI struct {
	src, dst  []rdapi.Torrent
	selectErr error
	added     int
	selected  []string
}

func (f *statefulAPI) ListAllTorrents(_ context.Context, token string) ([]rdapi.Torrent, error) {
	if token == "src" {
		return f.src, nil
	}
	return f.dst, nil
}

func (f *statefulAPI) AddMagnetByHash(ctx context.Context, _, hash string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	f.added++
	id := "new-id-" + hash
	f.dst = append(f.dst, rdapi.Torrent{ID: id, Hash: hash, Status: statusWaitingSelection})
	return id, nil
}

func (f *statefulAPI) SelectFilesAll(ctx context.Context, _, torrentID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if f.selectErr != nil {
		return f.selectErr
	}
	f.selected = append(f.selected, torrentID)
	for i := range f.dst {
		if f.dst[i].ID == torrentID {
			f.dst[i].Status = "downloaded"
		}
	}
	return nil
}

func (f *statefulAPI) DeleteTorrent(context.Context, string, string) error { return nil }

func runOnce(t *testing.T, api API, dryRun bool, timeout time.Duration) Stats {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	stats, err := NewRunner(api, RunnerConfig{
		SrcToken: "src",
		DstToken: "dst",
		Mode:     ModeAddOnly,
		DryRun:   dryRun,
	}).RunOnce(ctx)
	if err != nil {
		t.Fatalf("RunOnce failed: %v", err)
	}
	return stats
}

func TestResumeSelectionAfterRunTimeout(t *testing.T) {
	api := &statefulAPI{src: []rdapi.Torrent{{ID: "1", Hash: "A"}}}

	// The run times out between addMagnet and selectFiles.
	runOnce(t, api, false, 200*time.Millisecond)
	if len(api.dst) != 1 || api.dst[0].Status != statusWaitingSelection {
		t.Fatalf("expected one torrent waiting for selection, got %+v", api.dst)
	}

	stats := runOnce(t, api, false, time.Minute)
	if stats.Resumed != 1 || api.dst[0].Status != "downloaded" {
		t.Fatalf("expected selection to be resumed, stats=%+v dst=%+v", stats, api.dst)
	}
	if api.added != 1 {
		t.Fatalf("expected the magnet to be added once, got %d", api.added)
	}

	if stats := runOnce(t, api, false, time.Minute); stats.Resumed != 0 {
		t.Fatalf("did not expect a second resume, stats=%+v", stats)
	}
}

func TestResumeSelectionRetriesOnNextRun(t *testing.T) {
	api := &statefulAPI{
		src:       []rdapi.Torrent{{ID: "1", Hash: "a"}},
		dst:       []rdapi.Torrent{{ID: "d1", Hash: "a", Status: statusWaitingSelection}},
		selectErr: errors.New("status=503"),
	}
	if stats := runOnce(t, api, false, time.Minute); stats.Resumed != 0 || stats.AddErrors != 1 {
		t.Fatalf("unexpected stats while selection fails: %+v", stats)
	}

	api.selectErr = nil
	if stats := runOnce(t, api, false, time.Minute); stats.Resumed != 1 {
		t.Fatalf("expected resume once selection works, stats=%+v", stats)
	}
}

func TestResumeSelectionOnlyTouchesMirroredTorrents(t *testing.T) {
	api := &statefulAPI{
		src: []rdapi.Torrent{{ID: "1", Hash: "a"}, {ID: "2", Hash: "b"}},
		dst: []rdapi.Torrent{
			{ID: "done", Hash: "a", Status: "downloaded"},
			{ID: "stuck", Hash: "b", Status: statusWaitingSelection},
			{ID: "unrelated", Hash: "c", Status: statusWaitingSelection},
		},
	}

	runOnce(t, api, true, time.Minute)
	if len(api.selected) != 0 {
		t.Fatalf("dry run must not select files, got %v", api.selected)
	}

	runOnce(t, api, false, time.Minute)
	if len(api.selected) != 1 || api.selected[0] != "stuck" {
		t.Fatalf("expected only the stuck mirrored torrent, got %v", api.selected)
	}
}
