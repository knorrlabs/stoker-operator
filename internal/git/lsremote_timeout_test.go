package git

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

// TestRunWithContextAbandonsBlockedCall covers a connection attempt that never
// completes, which go-git gives no way to cancel.
func TestRunWithContextAbandonsBlockedCall(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := runWithContext(ctx, func() (Result, error) {
		<-release
		return Result{}, nil
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want deadline exceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("returned after %s, want about 50ms", elapsed)
	}
}

// TestLsRemoteTimesOutOnSilentServer covers a server that accepts the
// connection and never answers.
func TestLsRemoteTimesOutOnSilentServer(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := (&GoGitClient{}).LsRemote(ctx, "git://"+l.Addr().String()+"/repo.git", "main", nil)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want deadline exceeded", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("LsRemote ignored its context")
	}
}
