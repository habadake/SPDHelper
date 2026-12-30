//go:build !windows

package main

import (
	"context"
	"net"

	"nimaime/spdhelper/internal/config"
)

func loadStartupConfig(_ context.Context, path string) (config.Config, net.Listener, error) {
	c, err := config.Load(path)
	return c, nil, err
}

func startDesktop(context.Context, context.CancelFunc, func() string) <-chan struct{} {
	done := make(chan struct{})
	close(done)
	return done
}
