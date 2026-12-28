package server

import (
	"context"
	"errors"
	"log"
	"sync"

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

// Caller holds configMu for the duration of the read.
func (s *Server) refreshMaterialSnapshot(ctx context.Context, force bool) error {
	if s.Materials == nil {
		return errors.New("未配置耗材数据源")
	}
	_, err := s.materialSnapshots.get(ctx, s.Materials, force)
	return err
}

// Preloading is independent of periodic jobs and never triggers an import.
func (s *Server) RunMaterialPreload(ctx context.Context) {
	for ctx.Err() == nil {
		s.configMu.RLock()
		err := s.refreshMaterialSnapshot(ctx, false)
		s.configMu.RUnlock()
		if err != nil && ctx.Err() == nil {
			log.Printf("耗材全量快照预加载失败 (%T)", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-s.materialPreload:
		}
	}
}
