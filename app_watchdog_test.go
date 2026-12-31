package main

import (
	"context"
	"testing"
	"time"

	"nexvpn/internal/config"
	"nexvpn/internal/core"
)

// startWatchdogs must not block. The schedule loop waits on its ticker until
// the app context is cancelled; running it inline kept startup() from ever
// reaching the start-minimized / auto-connect steps and the "ready" diary log.
func TestStartWatchdogsReturnsPromptly(t *testing.T) {
	app := &App{store: config.NewStore(), engine: core.NewEngine()}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan struct{})
	go func() {
		app.startWatchdogs(ctx)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("startWatchdogs blocked startup")
	}
}
