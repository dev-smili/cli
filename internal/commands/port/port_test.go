package port

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/dev-smili/cli/internal/cmdutil"
	"github.com/dev-smili/cli/internal/execx/execxtest"
)

type signalCall struct {
	pid int
	sig syscall.Signal
}

type testFreer struct {
	freer
	run     *execxtest.Fake
	signals *[]signalCall
	out     *bytes.Buffer
	errOut  *bytes.Buffer
}

// newTestFreer builds a freer for goos whose commands print output and whose
// signals fail with signalErr.
func newTestFreer(goos, output string, signalErr error) testFreer {
	r := &execxtest.Fake{Handler: func(c execxtest.Call) (string, error) {
		if c.Mode == execxtest.Output {
			return output, nil
		}
		return "", nil
	}}
	signals := &[]signalCall{}
	var out, errOut bytes.Buffer
	f := freer{
		run:  r,
		goos: goos,
		signal: func(pid int, sig syscall.Signal) error {
			*signals = append(*signals, signalCall{pid, sig})
			return signalErr
		},
		out:    &out,
		errOut: &errOut,
	}
	return testFreer{freer: f, run: r, signals: signals, out: &out, errOut: &errOut}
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
		f := newTestFreer("linux", "1234\n", nil)
		got, err := f.listeningPIDs(t.Context(), 3000)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, []int{1234}) {
			t.Errorf("got %v", got)
		}
		if want := "output: lsof -ti TCP:3000 -sTCP:LISTEN"; f.run.Commands()[0] != want {
			t.Errorf("command = %q, want %q", f.run.Commands()[0], want)
		}
	})

	t.Run("treats an lsof failure as nothing listening", func(t *testing.T) {
		f := newTestFreer("darwin", "", nil)
		f.run.Handler = func(execxtest.Call) (string, error) {
			return "", errors.New("exit status 1")
		}
		got, err := f.listeningPIDs(t.Context(), 3000)
		if err != nil || len(got) != 0 {
			t.Errorf("got %v, %v; want no PIDs and no error", got, err)
		}
	})

	t.Run("reports a missing lsof", func(t *testing.T) {
		f := newTestFreer("linux", "", nil)
		f.run.Handler = func(execxtest.Call) (string, error) {
			return "", fmt.Errorf("exec: %w", exec.ErrNotFound)
		}
		_, err := f.listeningPIDs(t.Context(), 3000)
		if err == nil || !strings.Contains(err.Error(), "lsof") {
			t.Errorf("err = %v, want an lsof error", err)
		}
	})

	t.Run("uses netstat on windows", func(t *testing.T) {
		f := newTestFreer("windows", "  TCP  0.0.0.0:3000  0.0.0.0:0  LISTENING  42", nil)
		got, err := f.listeningPIDs(t.Context(), 3000)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, []int{42}) {
			t.Errorf("got %v", got)
		}
		if want := "output: netstat -ano -p TCP"; f.run.Commands()[0] != want {
			t.Errorf("command = %q, want %q", f.run.Commands()[0], want)
		}
	})
}

func TestEndProcess(t *testing.T) {
	for _, tc := range []struct {
		force bool
		want  syscall.Signal
	}{{false, syscall.SIGTERM}, {true, syscall.SIGKILL}} {
		t.Run(fmt.Sprintf("unix force=%v sends %v", tc.force, tc.want), func(t *testing.T) {
			f := newTestFreer("linux", "", nil)
			if err := f.endProcess(t.Context(), 1234, tc.force); err != nil {
				t.Fatal(err)
			}
			if want := []signalCall{{1234, tc.want}}; !slices.Equal(*f.signals, want) {
				t.Errorf("signals = %v, want %v", *f.signals, want)
			}
		})
	}

	for _, tc := range []struct {
		force bool
		want  string
	}{{false, "quiet: taskkill /PID 4321"}, {true, "quiet: taskkill /PID 4321 /F"}} {
		t.Run(fmt.Sprintf("windows force=%v", tc.force), func(t *testing.T) {
			f := newTestFreer("windows", "", nil)
			if err := f.endProcess(t.Context(), 4321, tc.force); err != nil {
				t.Fatal(err)
			}
			if got := f.run.Commands(); !slices.Equal(got, []string{tc.want}) {
				t.Errorf("commands = %q, want %q", got, tc.want)
			}
			if len(*f.signals) != 0 {
				t.Errorf("sent signals %v on windows", *f.signals)
			}
		})
	}
}

func TestFree(t *testing.T) {
	for _, arg := range []string{"abc", "0", "65536", "-1", "80.5"} {
		t.Run("rejects invalid port "+arg, func(t *testing.T) {
			f := newTestFreer("linux", "", nil)
			err := f.free(t.Context(), arg, false)
			if err == nil || !strings.Contains(err.Error(), "invalid port") {
				t.Fatalf("err = %v", err)
			}
			if len(f.run.Calls) != 0 {
				t.Errorf("ran %q before validating", f.run.Commands())
			}
		})
	}

	t.Run("reports when nothing is listening", func(t *testing.T) {
		f := newTestFreer("linux", "", nil)
		if err := f.free(t.Context(), "3000", false); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(f.out.String(), "No process listening on port 3000.") {
			t.Errorf("output = %q", f.out.String())
		}
	})

	t.Run("ends each listening process", func(t *testing.T) {
		f := newTestFreer("linux", "1234\n5678\n", nil)
		if err := f.free(t.Context(), "3000", true); err != nil {
			t.Fatal(err)
		}
		want := "Ended process 1234 on port 3000 (SIGKILL).\n" +
			"Ended process 5678 on port 3000 (SIGKILL).\n"
		if f.out.String() != want {
			t.Errorf("output = %q, want %q", f.out.String(), want)
		}
	})

	t.Run("reports a process it cannot end and exits non-zero", func(t *testing.T) {
		f := newTestFreer("linux", "1234\n", errors.New("operation not permitted"))
		if err := f.free(t.Context(), "3000", false); !errors.Is(err, cmdutil.ErrReported) {
			t.Fatalf("err = %v, want ErrReported", err)
		}
		want := "Failed to end process 1234 on port 3000. Try again with --force"
		if !strings.Contains(f.errOut.String(), want) {
			t.Errorf("stderr = %q", f.errOut.String())
		}
	})
}
