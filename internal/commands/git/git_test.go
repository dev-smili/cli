package git

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/huh"
	"github.com/dev-smili/cli/internal/cmdutil"
	"github.com/dev-smili/cli/internal/execx/execxtest"
)

// refs is sample `git for-each-ref` output: two stale branches, one healthy
// branch, and one with no upstream at all.
const refs = "feature-a\t[gone]\n" +
	"main\t\n" +
	"feature-b\t[gone]\n" +
	"local-only\t\n" +
	"ahead\t[ahead 2]\n"

func fakeGit(refsOutput string) *execxtest.Fake {
	return &execxtest.Fake{Handler: func(c execxtest.Call) (string, error) {
		if c.Mode == execxtest.Output && len(c.Args) > 0 && c.Args[0] == "for-each-ref" {
			return refsOutput, nil
		}
		return "", nil
	}}
}

func TestStaleBranches(t *testing.T) {
	t.Run("returns branches whose upstream is gone", func(t *testing.T) {
		got, err := StaleBranches(t.Context(), fakeGit(refs))
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"feature-a", "feature-b"}; !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("returns nothing when no branches are stale", func(t *testing.T) {
		got, err := StaleBranches(t.Context(), fakeGit("main\t\n"))
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Errorf("got %q, want none", got)
		}
	})

	t.Run("prunes remotes before inspecting branches", func(t *testing.T) {
		r := fakeGit("")
		if _, err := StaleBranches(t.Context(), r); err != nil {
			t.Fatal(err)
		}
		if got := r.Commands()[0]; got != "quiet: git fetch --prune" {
			t.Errorf("first command = %q", got)
		}
	})
}

func newTestCleaner(
	r *execxtest.Fake, choose selectFunc,
) (c cleaner, out, errOut *bytes.Buffer) {
	out, errOut = &bytes.Buffer{}, &bytes.Buffer{}
	if choose == nil {
		choose = func([]string) ([]string, error) {
			panic("prompt should not be shown")
		}
	}
	c = cleaner{run: r, choose: choose, out: out, errOut: errOut}
	return c, out, errOut
}

func deletes(r *execxtest.Fake) []string {
	var got []string
	for _, c := range r.Calls {
		if len(c.Args) == 3 && c.Args[0] == "branch" && c.Args[1] == "-D" {
			got = append(got, c.Args[2])
		}
	}
	return got
}

func TestClean(t *testing.T) {
	t.Run("fails with a friendly message when fetch fails", func(t *testing.T) {
		r := &execxtest.Fake{Handler: func(execxtest.Call) (string, error) {
			return "", errors.New("fatal: No remote repository specified.")
		}}
		c, _, _ := newTestCleaner(r, nil)
		err := c.clean(t.Context(), false)
		want := "could not check for stale branches"
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("reports when nothing is stale", func(t *testing.T) {
		c, out, _ := newTestCleaner(fakeGit("main\t\n"), nil)
		if err := c.clean(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "No stale branches") {
			t.Errorf("output = %q", out.String())
		}
	})

	t.Run("--force deletes every stale branch without prompting", func(t *testing.T) {
		r := fakeGit(refs)
		c, out, _ := newTestCleaner(r, nil)
		if err := c.clean(t.Context(), true); err != nil {
			t.Fatal(err)
		}
		want := []string{"feature-a", "feature-b"}
		if got := deletes(r); !slices.Equal(got, want) {
			t.Errorf("deleted %q, want %q", got, want)
		}
		if !strings.Contains(out.String(), "Deleted 2 branch(es).") {
			t.Errorf("output = %q", out.String())
		}
	})

	t.Run("deletes only the branches chosen in the prompt", func(t *testing.T) {
		r := fakeGit(refs)
		var offered []string
		c, _, _ := newTestCleaner(r, func(b []string) ([]string, error) {
			offered = b
			return []string{"feature-b"}, nil
		})
		if err := c.clean(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		if want := []string{"feature-a", "feature-b"}; !slices.Equal(offered, want) {
			t.Errorf("offered %q, want %q", offered, want)
		}
		if got, want := deletes(r), []string{"feature-b"}; !slices.Equal(got, want) {
			t.Errorf("deleted %q, want %q", got, want)
		}
	})

	t.Run("does nothing when the prompt is cancelled", func(t *testing.T) {
		r := fakeGit(refs)
		c, out, _ := newTestCleaner(r, func([]string) ([]string, error) {
			return nil, huh.ErrUserAborted
		})
		if err := c.clean(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		if got := deletes(r); len(got) != 0 {
			t.Errorf("deleted %q, want none", got)
		}
		if !strings.Contains(out.String(), "Cancelled.") {
			t.Errorf("output = %q", out.String())
		}
	})

	t.Run("keeps going past a failed delete and exits non-zero", func(t *testing.T) {
		r := &execxtest.Fake{Handler: func(c execxtest.Call) (string, error) {
			switch {
			case c.Args[0] == "for-each-ref":
				return refs, nil
			case c.String() == "git branch -D feature-a":
				return "", errors.New("failed")
			}
			return "", nil
		}}
		c, out, errOut := newTestCleaner(r, nil)
		if err := c.clean(t.Context(), true); !errors.Is(err, cmdutil.ErrReported) {
			t.Fatalf("err = %v, want ErrReported", err)
		}
		if !strings.Contains(errOut.String(), "Failed to delete branch 'feature-a'.") {
			t.Errorf("stderr = %q", errOut.String())
		}
		if !strings.Contains(out.String(), "Deleted 1 branch(es).") {
			t.Errorf("output = %q", out.String())
		}
	})
}
