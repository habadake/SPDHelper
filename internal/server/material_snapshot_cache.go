package server

import (
	"context"
	"log"
	"sync"
	"time"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/materials"
)

type materialSnapshotLoad struct {
	done   chan struct{}
	result materials.Result
	err    error
}

type materialSnapshotCache struct {
	mu       sync.Mutex
	snapshot *materials.Result
	loading  *materialSnapshotLoad
}

func (c *materialSnapshotCache) get(ctx context.Context, repo materials.Repository, refresh bool) (materials.Result, error) {
	c.mu.Lock()
	if !refresh && c.snapshot != nil {
		result := *c.snapshot
		c.mu.Unlock()
		return result, nil
	}
	if pending := c.loading; pending != nil {
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return materials.Result{}, ctx.Err()
		case <-pending.done:
			return pending.result, pending.err
		}
	}
	load := &materialSnapshotLoad{done: make(chan struct{})}
	c.loading = load
	c.mu.Unlock()

	load.result, load.err = repo.Snapshot(ctx, materials.Filter{Page: 1, PageSize: 50})
	c.mu.Lock()
	if load.err == nil {
		c.snapshot = &load.result
	}
	c.loading = nil
	close(load.done)
	c.mu.Unlock()
	return load.result, load.err
}

// Reset runs with configMu held exclusively, after readers of the old source finish.
func (c *materialSnapshotCache) reset() {
	c.mu.Lock()
	c.snapshot = nil
	c.mu.Unlock()
}

func (s *Server) materialRefreshInterval() time.Duration {
	s.configMu.RLock()
	defer s.configMu.RUnlock()
	minutes := s.Config.Server.MaterialRefreshMinutes
	if minutes == 0 {
		minutes = config.DefaultMaterialRefreshMinutes
	}
	return time.Duration(minutes) * time.Minute
}

func (s *Server) refreshMaterialSnapshot(ctx context.Context, refresh bool) {
	s.configMu.RLock()
	defer s.configMu.RUnlock()
	if s.Materials == nil || ctx.Err() != nil {
		return
	}
	if _, err := s.materialSnapshots.get(ctx, s.Materials, refresh); err != nil && ctx.Err() == nil {
		log.Printf("耗材全量快照刷新失败 (%T)", err)
	}
}

// RunMaterialSnapshotRefresh loads a full snapshot on startup and refreshes it
// on the configured schedule until the server context is canceled.
func (s *Server) RunMaterialSnapshotRefresh(ctx context.Context) {
	ticker := time.NewTicker(s.materialRefreshInterval())
	defer ticker.Stop()
	s.refreshMaterialSnapshot(ctx, false)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.refreshMaterialSnapshot(ctx, true)
		case <-s.materialSchedule:
			ticker.Reset(s.materialRefreshInterval())
			s.refreshMaterialSnapshot(ctx, false)
		}
	}
}
