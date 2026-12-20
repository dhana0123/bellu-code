package main

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// parentPIDEnv names the process that owns this server. The desktop app sets
// it to its own process id so a force-killed app does not leave the server
// running.
const parentPIDEnv = "BELLU_PARENT_PID"

const parentPollInterval = time.Second

// withParentWatch returns a context that ends when ctx ends or when the
// process named by BELLU_PARENT_PID no longer exists. Without a valid value it
// returns ctx unchanged.
func withParentWatch(ctx context.Context, getenv func(string) string) context.Context {
	pid, err := strconv.Atoi(strings.TrimSpace(getenv(parentPIDEnv)))
	if err != nil || pid <= 0 {
		return ctx
	}
	return watchParent(ctx, pid, parentPollInterval, processAlive)
}

// watchParent cancels the returned context once alive(pid) reports false.
func watchParent(ctx context.Context, pid int, every time.Duration, alive func(int) bool) context.Context {
	out, cancel := context.WithCancel(ctx)
	go func() {
		defer cancel()
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-out.Done():
				return
			case <-t.C:
				if !alive(pid) {
					return
				}
			}
		}
	}()
	return out
}
