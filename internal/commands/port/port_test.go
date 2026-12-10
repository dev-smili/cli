package port

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/dev-smili/cli/internal/cmdutil"
	"github.com/dev-smili/cli/internal/execx/execxtest"
)

type signalCall struct {
	pid int
	sig syscall.Signal
}

type testEnder struct {
	ender
	run     *execxtest.Fake
	signals *[]signalCall
	sleeps  *int
	out     *bytes.Buffer
	errOut  *bytes.Buffer
}

// newTestEnder builds an ender for goos whose commands print output and whose
// signals fail with signalErr.
func newTestEnder(goos, output string, signalErr error) testEnder {
	r := &execxtest.Fake{Handler: func(c execxtest.Call) (string, error) {
		if c.Mode == execxtest.Output {
			return output, nil
		}
		return "", nil
	}}
	signals := &[]signalCall{}
	sleeps := new(int)
	var out, errOut bytes.Buffer
	e := ender{
		run:  r,
		goos: goos,
		signal: func(pid int, sig syscall.Signal) error {
			*signals = append(*signals, signalCall{pid, sig})
			return signalErr
		},
		sleep: func(context.Context, time.Duration) error {
			*sleeps++
			return nil
		},
		out:    &out,
		errOut: &errOut,
	}
	return testEnder{
		ender: e, run: r, signals: signals, sleeps: sleeps, out: &out, errOut: &errOut,
	}
}

// lsofByPort answers each lsof call with the output for its port, taking the
// next answer on every call and repeating the last one.
func lsofByPort(answers map[string][]string) func(execxtest.Call) (string, error) {
	calls := map[string]int{}
	return func(c execxtest.Call) (string, error) {
		if c.Mode != execxtest.Output {
			return "", nil
		}
		port := strings.TrimPrefix(c.Args[2], "TCP:")
		list := answers[port]
		if len(list) == 0 {
			return "", errors.New("exit status 1")
		}
		i := min(calls[port], len(list)-1)
		calls[port]++
		return list[i], nil
	}
}

func TestParsePorts(t *testing.T) {
	tests := map[string]struct {
		in   []string
		want []int
	}{
		"single":         {[]string{"3000"}, []int{3000}},
		"several":        {[]string{"3000", "5173"}, []int{3000, 5173}},
		"range":          {[]string{"8000-8002"}, []int{8000, 8001, 8002}},
		"one-port range": {[]string{"8000-8000"}, []int{8000}},
		"mixed, deduped": {
			[]string{"8001", "8000-8002", "8001"}, []int{8001, 8000, 8002},
		},
		"range at the extremes": {[]string{"65534-65535"}, []int{65534, 65535}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := parsePorts(tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}

	for _, arg := range []string{
		"abc", "0", "65536", "-1", "80.5",
		"3000-", "-3000", "3005-3000", "1-65536", "1-2-3",
	} {
		t.Run("rejects "+arg, func(t *testing.T) {
			if _, err := parsePorts([]string{"3000", arg}); err == nil ||
				!strings.Contains(err.Error(), "invalid port") {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestParseLsof(t *testing.T) {
	tests := map[string]struct {
		in   string
		want []int
	}{
		"multiple PIDs":  {"1234\n5678\n", []int{1234, 5678}},
		"nothing":        {"", nil},
		"duplicate PIDs": {"1234\n1234\n", []int{1234}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := parseLsof(tc.in); !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseNetstat(t *testing.T) {
	t.Run("dedupes PIDs and matches the exact port", func(t *testing.T) {
		out := strings.Join([]string{
			"Active Connections",
			"  Proto  Local Address    Foreign Address  State        PID",
			"  TCP    127.0.0.1:3000   0.0.0.0:0        LISTENING    4321",
			"  TCP    [::1]:3000       [::]:0           LISTENING    4321",
			"  TCP    127.0.0.1:30000  0.0.0.0:0        LISTENING    9999",
			"  TCP    127.0.0.1:3000   10.0.0.2:5555    ESTABLISHED  7777",
		}, "\r\n")
		if got, want := parseNetstat(out, 3000), []int{4321}; !slices.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("ignores PID 0", func(t *testing.T) {
		out := "  TCP    127.0.0.1:3000    0.0.0.0:0    LISTENING    0"
		if got := parseNetstat(out, 3000); len(got) != 0 {
			t.Errorf("got %v, want none", got)
		}
	})
}

func TestListeningPIDs(t *testing.T) {
	t.Run("uses lsof on unix", func(t *testing.T) {
		e := newTestEnder("linux", "1234\n", nil)
		got, err := e.listeningPIDs(t.Context(), 3000)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, []int{1234}) {
			t.Errorf("got %v", got)
		}
		if want := "output: lsof -nP -ti TCP:3000 -sTCP:LISTEN"; e.run.Commands()[0] != want {
			t.Errorf("command = %q, want %q", e.run.Commands()[0], want)
		}
	})

	t.Run("treats an lsof failure as nothing listening", func(t *testing.T) {
		e := newTestEnder("darwin", "", nil)
		e.run.Handler = func(execxtest.Call) (string, error) {
			return "", errors.New("exit status 1")
		}
		got, err := e.listeningPIDs(t.Context(), 3000)
		if err != nil || len(got) != 0 {
			t.Errorf("got %v, %v; want no PIDs and no error", got, err)
		}
	})

	t.Run("reports a missing lsof", func(t *testing.T) {
		e := newTestEnder("linux", "", nil)
		e.run.Handler = func(execxtest.Call) (string, error) {
			return "", fmt.Errorf("exec: %w", exec.ErrNotFound)
		}
		_, err := e.listeningPIDs(t.Context(), 3000)
		if err == nil || !strings.Contains(err.Error(), "lsof") {
			t.Errorf("err = %v, want an lsof error", err)
		}
	})

	t.Run("uses netstat on windows", func(t *testing.T) {
		e := newTestEnder("windows", "  TCP  0.0.0.0:3000  0.0.0.0:0  LISTENING  42", nil)
		got, err := e.listeningPIDs(t.Context(), 3000)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, []int{42}) {
			t.Errorf("got %v", got)
		}
		if want := "output: netstat -ano -p TCP"; e.run.Commands()[0] != want {
			t.Errorf("command = %q, want %q", e.run.Commands()[0], want)
		}
	})
}

func TestEndProcess(t *testing.T) {
	for _, tc := range []struct {
		force bool
		want  syscall.Signal
	}{{false, syscall.SIGTERM}, {true, syscall.SIGKILL}} {
		t.Run(fmt.Sprintf("unix force=%v sends %v", tc.force, tc.want), func(t *testing.T) {
			e := newTestEnder("linux", "", nil)
			if err := e.endProcess(t.Context(), 1234, tc.force); err != nil {
				t.Fatal(err)
			}
			if want := []signalCall{{1234, tc.want}}; !slices.Equal(*e.signals, want) {
				t.Errorf("signals = %v, want %v", *e.signals, want)
			}
		})
	}

	t.Run("treats an exited process as ended", func(t *testing.T) {
		e := newTestEnder("linux", "", os.ErrProcessDone)
		if err := e.endProcess(t.Context(), 1234, false); err != nil {
			t.Errorf("err = %v", err)
		}
	})

	for _, tc := range []struct {
		force bool
		want  string
	}{{false, "quiet: taskkill /PID 4321"}, {true, "quiet: taskkill /PID 4321 /F"}} {
		t.Run(fmt.Sprintf("windows force=%v", tc.force), func(t *testing.T) {
			e := newTestEnder("windows", "", nil)
			if err := e.endProcess(t.Context(), 4321, tc.force); err != nil {
				t.Fatal(err)
			}
			if got := e.run.Commands(); !slices.Equal(got, []string{tc.want}) {
				t.Errorf("commands = %q, want %q", got, tc.want)
			}
			if len(*e.signals) != 0 {
				t.Errorf("sent signals %v on windows", *e.signals)
			}
		})
	}
}

func TestEnd(t *testing.T) {
	t.Run("validates every port before doing anything", func(t *testing.T) {
		e := newTestEnder("linux", "1234\n", nil)
		err := e.end(t.Context(), []string{"3000", "abc"}, true, 0)
		if err == nil || !strings.Contains(err.Error(), "invalid port") {
			t.Fatalf("err = %v", err)
		}
		if len(e.run.Calls) != 0 {
			t.Errorf("ran %q before validating", e.run.Commands())
		}
	})

	t.Run("reports when nothing is listening", func(t *testing.T) {
		e := newTestEnder("linux", "", nil)
		if err := e.end(t.Context(), []string{"3000"}, false, time.Second); err != nil {
			t.Fatal(err)
		}
		if got, want := e.out.String(), "No process listening on port 3000.\n"; got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
	})

	t.Run("kill ends each process on each port without waiting", func(t *testing.T) {
		e := newTestEnder("linux", "", nil)
		e.run.Handler = lsofByPort(map[string][]string{
			"3000": {"1234\n5678\n"},
			"3002": {"9999\n"},
		})
		if err := e.end(t.Context(), []string{"3000-3002"}, true, 0); err != nil {
			t.Fatal(err)
		}
		want := "Killed process 1234 on port 3000.\n" +
			"Killed process 5678 on port 3000.\n" +
			"No process listening on port 3001.\n" +
			"Killed process 9999 on port 3002.\n"
		if got := e.out.String(); got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
		if *e.sleeps != 0 {
			t.Errorf("slept %d times", *e.sleeps)
		}
	})

	t.Run("signals a process on several ports once", func(t *testing.T) {
		e := newTestEnder("linux", "1234\n", nil)
		if err := e.end(t.Context(), []string{"3000", "3001"}, true, 0); err != nil {
			t.Fatal(err)
		}
		if want := []signalCall{{1234, syscall.SIGKILL}}; !slices.Equal(*e.signals, want) {
			t.Errorf("signals = %v, want %v", *e.signals, want)
		}
	})

	t.Run("stop waits for each process to release its port", func(t *testing.T) {
		e := newTestEnder("linux", "", nil)
		e.run.Handler = lsofByPort(map[string][]string{
			"3000": {"1234\n", "1234\n", ""},
			"5173": {"5678\n", ""},
		})
		err := e.end(t.Context(), []string{"3000", "5173"}, false, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		want := "Stopped process 1234 on port 3000.\n" +
			"Stopped process 5678 on port 5173.\n"
		if got := e.out.String(); got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
		if *e.sleeps != 2 {
			t.Errorf("slept %d times, want 2", *e.sleeps)
		}
		wantSignals := []signalCall{{1234, syscall.SIGTERM}, {5678, syscall.SIGTERM}}
		if !slices.Equal(*e.signals, wantSignals) {
			t.Errorf("signals = %v, want %v", *e.signals, wantSignals)
		}
	})

	t.Run("stop reports a process still listening after the timeout", func(t *testing.T) {
		e := newTestEnder("linux", "1234\n", nil)
		err := e.end(t.Context(), []string{"3000"}, false, time.Second)
		if !errors.Is(err, cmdutil.ErrReported) {
			t.Fatalf("err = %v, want ErrReported", err)
		}
		want := "Process 1234 on port 3000 is still running after 1s. " +
			"Run `smili port kill 3000` to force it.\n"
		if got := e.errOut.String(); got != want {
			t.Errorf("stderr = %q, want %q", got, want)
		}
		if want := int(time.Second / pollInterval); *e.sleeps != want {
			t.Errorf("slept %d times, want %d", *e.sleeps, want)
		}
	})

	t.Run("stop with no timeout does not wait", func(t *testing.T) {
		e := newTestEnder("linux", "1234\n", nil)
		if err := e.end(t.Context(), []string{"3000"}, false, 0); err != nil {
			t.Fatal(err)
		}
		want := "Asked process 1234 on port 3000 to stop.\n"
		if got := e.out.String(); got != want {
			t.Errorf("output = %q, want %q", got, want)
		}
		if *e.sleeps != 0 {
			t.Errorf("slept %d times", *e.sleeps)
		}
	})

	t.Run("stop gives up when the context is cancelled", func(t *testing.T) {
		e := newTestEnder("linux", "1234\n", nil)
		e.sleep = func(context.Context, time.Duration) error { return context.Canceled }
		err := e.end(t.Context(), []string{"3000"}, false, time.Second)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	})

	t.Run("reports a process it cannot end and exits non-zero", func(t *testing.T) {
		e := newTestEnder("linux", "1234\n", errors.New("operation not permitted"))
		err := e.end(t.Context(), []string{"3000"}, true, 0)
		if !errors.Is(err, cmdutil.ErrReported) {
			t.Fatalf("err = %v, want ErrReported", err)
		}
		want := "Failed to kill process 1234 on port 3000: operation not permitted. " +
			"You may need elevated privileges.\n"
		if got := e.errOut.String(); got != want {
			t.Errorf("stderr = %q, want %q", got, want)
		}
	})

	t.Run("points windows users at kill when a graceful stop fails", func(t *testing.T) {
		e := newTestEnder("windows", "  TCP  0.0.0.0:3000  0.0.0.0:0  LISTENING  42", nil)
		e.run.Handler = func(c execxtest.Call) (string, error) {
			if c.Mode == execxtest.Quiet {
				return "", errors.New("exit status 128")
			}
			return "  TCP  0.0.0.0:3000  0.0.0.0:0  LISTENING  42", nil
		}
		err := e.end(t.Context(), []string{"3000"}, false, time.Second)
		if !errors.Is(err, cmdutil.ErrReported) {
			t.Fatalf("err = %v, want ErrReported", err)
		}
		if !strings.Contains(e.errOut.String(), "run `smili port kill 3000` to force it") {
			t.Errorf("stderr = %q", e.errOut.String())
		}
	})
}
