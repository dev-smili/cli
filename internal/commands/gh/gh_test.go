package gh

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/dev-smili/cli/internal/execx/execxtest"
)

func TestIsInstalled(t *testing.T) {
	t.Run("true when gh runs", func(t *testing.T) {
		r := &execxtest.Fake{}
		if !IsInstalled(t.Context(), r) {
			t.Fatal("IsInstalled() = false, want true")
		}
		want := []string{"quiet: gh --version"}
		if got := r.Commands(); !slices.Equal(got, want) {
			t.Errorf("commands = %q, want %q", got, want)
		}
	})

	t.Run("false when gh cannot run", func(t *testing.T) {
		r := &execxtest.Fake{Handler: func(execxtest.Call) (string, error) {
			return "", errors.New("not found")
		}}
		if IsInstalled(t.Context(), r) {
			t.Fatal("IsInstalled() = true, want false")
		}
	})
}

func TestLogin(t *testing.T) {
	t.Run("fails with an install hint when gh is missing", func(t *testing.T) {
		r := &execxtest.Fake{Handler: func(execxtest.Call) (string, error) {
			return "", errors.New("not found")
		}}
		err := login(t.Context(), r, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "is not installed") {
			t.Fatalf("err = %v, want an 'is not installed' error", err)
		}
		if len(r.Calls) != 1 {
			t.Errorf("made %d calls, want only the version check", len(r.Calls))
		}
	})

	t.Run("skips login when already authenticated", func(t *testing.T) {
		r := &execxtest.Fake{}
		var out bytes.Buffer
		if err := login(t.Context(), r, &out); err != nil {
			t.Fatal(err)
		}
		want := []string{
			"quiet: gh --version",
			"quiet: gh auth status",
			"interactive: gh auth setup-git",
		}
		if got := r.Commands(); !slices.Equal(got, want) {
			t.Errorf("commands = %q, want %q", got, want)
		}
		if !strings.Contains(out.String(), "already authenticated") {
			t.Errorf("output = %q", out.String())
		}
	})

	t.Run("launches login when not authenticated", func(t *testing.T) {
		r := &execxtest.Fake{Handler: func(c execxtest.Call) (string, error) {
			if c.String() == "gh auth status" {
				return "", errors.New("not logged in")
			}
			return "", nil
		}}
		var out bytes.Buffer
		if err := login(t.Context(), r, &out); err != nil {
			t.Fatal(err)
		}
		want := []string{
			"quiet: gh --version",
			"quiet: gh auth status",
			"interactive: gh auth login",
			"interactive: gh auth setup-git",
		}
		if got := r.Commands(); !slices.Equal(got, want) {
			t.Errorf("commands = %q, want %q", got, want)
		}
		if !strings.Contains(out.String(), "launching interactive login") {
			t.Errorf("output = %q", out.String())
		}
	})

	t.Run("stops when login fails", func(t *testing.T) {
		r := &execxtest.Fake{Handler: func(c execxtest.Call) (string, error) {
			if c.String() == "gh auth status" || c.String() == "gh auth login" {
				return "", errors.New("failed")
			}
			return "", nil
		}}
		if err := login(t.Context(), r, &bytes.Buffer{}); err == nil {
			t.Fatal("err = nil, want an error")
		}
		if got := r.Calls[len(r.Calls)-1].String(); got != "gh auth login" {
			t.Errorf("last call = %q, want setup-git to be skipped", got)
		}
	})
}
