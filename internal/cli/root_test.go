package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/dev-smili/cli/internal/execx/execxtest"
)

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := NewRootCommand("1.2.3", &execxtest.Fake{})
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func TestHelpListsCommands(t *testing.T) {
	out, err := run(t, "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"docker", "gh", "git", "port"} {
		if !strings.Contains(out, want) {
			t.Errorf("help is missing %q:\n%s", want, out)
		}
	}
}

func TestVersion(t *testing.T) {
	out, err := run(t, "--version")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "1.2.3") {
		t.Errorf("output = %q", out)
	}
}

func TestUsageShownForArgumentErrors(t *testing.T) {
	out, err := run(t, "port", "stop")
	if err == nil {
		t.Fatal("err = nil, want an argument error")
	}
	if !strings.Contains(out, "Usage:") {
		t.Errorf("usage not shown:\n%s", out)
	}
}

func TestUsageHiddenForCommandFailures(t *testing.T) {
	out, err := run(t, "port", "kill", "abc")
	if err == nil || !strings.Contains(err.Error(), "invalid port") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(out, "Usage:") {
		t.Errorf("usage shown for a command failure:\n%s", out)
	}
}
