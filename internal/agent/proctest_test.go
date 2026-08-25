package agent

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// markerNum makes every spawned sleep's argument unique per test
// invocation, so pgrep can never cross-match a leftover from an earlier
// (failed) run — ghosts must not fail future runs.
var markerNum atomic.Int64

func marker() string {
	return fmt.Sprintf("sleep 876.5%d", markerNum.Add(1))
}

func alive(t *testing.T, m string) bool {
	t.Helper()
	out, err := exec.Command("pgrep", "-f", m).Output()
	if err != nil {
		return false // pgrep exits 1 when nothing matches
	}
	return strings.TrimSpace(string(out)) != ""
}

// waitDead polls until the marker process is gone (SIGKILL delivery
// plus the zombie-reap window can lag a single snapshot check).
func waitDead(t *testing.T, m string, deadline time.Duration) bool {
	t.Helper()
	for start := time.Now(); time.Since(start) < deadline; {
		if !alive(t, m) {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

// The regression test for the orphaned-server death loop: `npm start &`
// used to escape the kill because only the direct bash child died. Now
// every command runs in its own process group and the WHOLE group gets
// SIGKILLed on timeout.
func TestRunShellTimeoutKillsBackgroundedChildren(t *testing.T) {
	m := marker()
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()
	result, _, err := runShellTool(ctx, []byte(fmt.Sprintf(`{"command":"%s & %s"}`, m, m)))
	if err == nil {
		t.Fatal("killed run should report an error")
	}
	if !strings.Contains(result, "timed out") {
		t.Fatalf("expected timeout message, got: %s", result)
	}
	if !waitDead(t, m, 2*time.Second) {
		t.Fatal("backgrounded children survived the timeout kill — orphans again")
	}
}

// The session-exit guarantee: groups spawned by run_shell (including
// ones whose direct child already exited, i.e. backgrounded servers)
// die when the agent shuts down.
func TestKillSpawnedGroupsReapsBackgroundServers(t *testing.T) {
	KillSpawnedGroups() // clear state from other tests
	m := marker()
	result, _, err := runShellTool(context.Background(), []byte(fmt.Sprintf(`{"command":"%s & echo started"}`, m)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result, "started") {
		t.Fatalf("unexpected result: %s", result)
	}
	if !alive(t, m) {
		t.Fatal("backgrounded sleep should still be running (that's the server case)")
	}
	KillSpawnedGroups()
	if !waitDead(t, m, 2*time.Second) {
		t.Fatal("KillSpawnedGroups left a backgrounded process alive")
	}
}

func TestRunShellInterruptKillsGroup(t *testing.T) {
	m := marker()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(300 * time.Millisecond)
		cancel() // simulate esc interrupt mid-run
	}()
	result, _, err := runShellTool(ctx, []byte(fmt.Sprintf(`{"command":"%s & %s"}`, m, m)))
	if err == nil {
		t.Fatal("interrupted run should report an error")
	}
	if !strings.Contains(result, "interrupted") {
		t.Fatalf("expected interrupt message, got: %s", result)
	}
	if !waitDead(t, m, 2*time.Second) {
		t.Fatal("backgrounded children survived the interrupt kill")
	}
}

func TestRunShellStillWorksNormally(t *testing.T) {
	result, _, err := runShellTool(context.Background(), []byte(`{"command":"echo hello && exit 3"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result, "hello") || !strings.Contains(result, "exit 3") {
		t.Fatalf("normal run broken: %s", result)
	}
}
