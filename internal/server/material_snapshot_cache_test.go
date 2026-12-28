package server

import (
	"context"
	"errors"
	"testing"

	"nimaime/spdhelper/internal/materials"
)

type snapshotRepository struct {
	materials.Repository
	load func(context.Context, materials.Filter) (materials.Result, error)
}

func (r snapshotRepository) Snapshot(ctx context.Context, f materials.Filter) (materials.Result, error) {
	return r.load(ctx, f)
}

func TestMaterialSnapshotKeepsLastSuccessfulData(t *testing.T) {
	ctx := context.Background()
	refreshErr := errors.New("refresh failed")
	var cache materialSnapshotCache
	var calls int64
	repo := snapshotRepository{load: func(_ context.Context, f materials.Filter) (materials.Result, error) {
		if f != (materials.Filter{Page: 1, PageSize: 50}) {
			t.Errorf("unexpected full snapshot filter: %+v", f)
		}
		calls++
		if calls == 2 {
			return materials.Result{}, refreshErr
		}
		return materials.Result{Total: calls}, nil
	}}
	check := func(force bool, total, wantCalls int64) {
		t.Helper()
		result, err := cache.get(ctx, repo, force)
		if err != nil || result.Total != total || calls != wantCalls {
			t.Fatalf("snapshot = (%d, %v), calls = %d, want (%d, nil), calls = %d", result.Total, err, calls, total, wantCalls)
		}
	}
	check(false, 1, 1)
	if _, err := cache.get(ctx, repo, true); !errors.Is(err, refreshErr) {
		t.Fatalf("refresh error = %v, want %v", err, refreshErr)
	}
	check(false, 1, 2)
	check(true, 3, 3)
	check(false, 3, 3)
	cache.reset()
	check(false, 4, 4)
}
