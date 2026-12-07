package claudecli

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	// gracePeriod is how long claude has to end its own commands after the
	// signal that cuts it, before the adapter kills it and its descendants.
	// claude 2.1.319 takes about 2.4 seconds when its commands ignore the
	// signal.
	gracePeriod = 5 * time.Second
	// pollInterval is how often the adapter looks for new descendants of
	// claude while it waits for it to end.
	pollInterval = 100 * time.Millisecond
	// maxSweeps bounds the rounds of kills: each one kills what the last one
	// found, and a process can start a child before it dies.
	maxSweeps = 10
	// reapTimeout bounds how long cut waits, after the kills, for the killed
	// processes to be gone. A killed process whose parent died lives on until
	// PID 1 reaps it.
	reapTimeout = 5 * time.Second
)

// cut ends claude, whose PID is pid, and every process it started, including
// the ones in a process group of their own, as the commands of its Bash tool.
// First it sends SIGTERM to the process group of claude, so claude can end its
// commands; if claude has not ended after gracePeriod, it kills it. Either way
// it then kills every descendant it saw while claude was alive, and their
// descendants, because a descendant whose parent died has PID 1 as parent and
// can no longer be told apart. exited is closed when the Wait of claude
// returns, which also waits for its output: a descendant that keeps the output
// open delays it, so cut also stops waiting when claude is no longer alive.
// cut returns when none of those processes is alive, or after reapTimeout
// even if some is. If ps fails, cut finds no descendant and only the process
// group of claude is cut.
func cut(ctx context.Context, pid int, exited <-chan struct{}) {
	seen := map[int]bool{pid: true}
	descendants(ctx, seen)
	_ = syscall.Kill(-pid, syscall.SIGTERM)

	grace := time.NewTimer(gracePeriod)
	defer grace.Stop()
	poll := time.NewTicker(pollInterval)
	defer poll.Stop()
wait:
	for {
		select {
		case <-exited:
			break wait
		case <-grace.C:
			break wait
		case <-poll.C:
			if !alive(pid) {
				break wait
			}
			descendants(ctx, seen)
		}
	}

	for range maxSweeps {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		for p := range seen {
			_ = syscall.Kill(p, syscall.SIGKILL)
		}
		if !descendants(ctx, seen) {
			break
		}
	}
	awaitGone(seen)
}

// descendants adds to seen every live process whose parent is in seen, and
// reports whether it added any. It reads the processes with ps, which macOS
// and Linux share; if ps fails, it adds nothing.
func descendants(ctx context.Context, seen map[int]bool) bool {
	parents, err := processes(ctx)
	if err != nil {
		return false
	}
	added := false
	for grew := true; grew; {
		grew = false
		for p, parent := range parents {
			if !seen[p] && seen[parent] {
				seen[p] = true
				grew, added = true, true
			}
		}
	}
	return added
}

// processes returns the parent of every live process.
func processes(ctx context.Context) (map[int]int, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-A", "-o", "pid=", "-o", "ppid=").Output()
	if err != nil {
		return nil, err
	}
	parents := map[int]int{}
	s := bufio.NewScanner(bytes.NewReader(out))
	for s.Scan() {
		fields := strings.Fields(s.Text())
		if len(fields) != 2 {
			continue
		}
		p, err1 := strconv.Atoi(fields[0])
		parent, err2 := strconv.Atoi(fields[1])
		if err1 == nil && err2 == nil {
			parents[p] = parent
		}
	}
	return parents, s.Err()
}

// awaitGone waits until no process in pids is alive, or reapTimeout passes.
func awaitGone(pids map[int]bool) {
	deadline := time.Now().Add(reapTimeout)
	for p := range pids {
		for alive(p) && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// alive reports whether the process pid exists, even as a zombie.
func alive(pid int) bool {
	return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}
