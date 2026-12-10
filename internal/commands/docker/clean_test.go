package docker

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

const (
	containersOut = "c1\tweb\tnginx:latest\trunning\t2 hours ago\n" +
		"c2\tdb\tpostgres:17\texited\t3 days ago\n"
	imagesOut = "i1\tnginx\tlatest\t190MB\t2 weeks ago\n" +
		"i2\tpostgres\t17\t430MB\t3 weeks ago\n" +
		"i3\t<none>\t<none>\t80MB\t5 weeks ago\n"
	volumesOut  = "pgdata\tlocal\n"
	networksOut = "n1\tapp_default\tbridge\tlocal\n"
	dfOut       = "Images\t700MB\nContainers\t2kB\nLocal Volumes\t1GB\n" +
		"Build Cache\t1.5GB\n"
)

// fakeDocker answers the listing commands with the sample output above, or
// with empty output when empty is set.
func fakeDocker(empty bool, fail ...string) *execxtest.Fake {
	return &execxtest.Fake{Handler: func(c execxtest.Call) (string, error) {
		if slices.Contains(fail, c.String()) {
			return "", errors.New("failed")
		}
		if c.Mode != execxtest.Output || empty {
			return "", nil
		}
		switch c.Args[0] + " " + c.Args[1] {
		case "container ls":
			return containersOut, nil
		case "image ls":
			return imagesOut, nil
		case "volume ls":
			return volumesOut, nil
		case "network ls":
			return networksOut, nil
		case "system df":
			return dfOut, nil
		}
		return "", nil
	}}
}

// removals returns the commands that change anything.
func removals(r *execxtest.Fake) []string {
	var got []string
	for _, c := range r.Calls {
		if c.Mode == execxtest.Quiet && c.String() != "docker info" {
			got = append(got, c.String())
		}
	}
	return got
}

func noPrompts() prompts {
	return prompts{
		choose: func(string, []option) ([]string, error) {
			panic("prompt should not be shown")
		},
		confirm: func(string) (bool, error) {
			panic("prompt should not be shown")
		},
	}
}

func newTestCleaner(
	r *execxtest.Fake, p prompts,
) (c cleaner, out, errOut *bytes.Buffer) {
	out, errOut = &bytes.Buffer{}, &bytes.Buffer{}
	return cleaner{run: r, prompts: p, out: out, errOut: errOut}, out, errOut
}

func TestClean(t *testing.T) {
	t.Run("fails when docker is unavailable", func(t *testing.T) {
		c, _, _ := newTestCleaner(fakeDocker(false, "docker info"), noPrompts())
		if err := c.clean(t.Context(), true); !errors.Is(err, errNoDocker) {
			t.Fatalf("err = %v, want errNoDocker", err)
		}
	})

	t.Run("--force removes everything without prompting", func(t *testing.T) {
		r := fakeDocker(false)
		c, out, _ := newTestCleaner(r, noPrompts())
		if err := c.clean(t.Context(), true); err != nil {
			t.Fatal(err)
		}
		want := []string{
			"docker container stop c1",
			"docker container rm --force c1",
			"docker container rm --force c2",
			"docker image rm nginx:latest",
			"docker image rm postgres:17",
			"docker image rm i3",
			"docker volume rm pgdata",
			"docker network rm n1",
			"docker builder prune --all --force",
		}
		if got := removals(r); !slices.Equal(got, want) {
			t.Errorf("ran:\n%s\nwant:\n%s",
				strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		for _, line := range []string{
			"Removed 2 containers.", "Removed 3 images.", "Removed 1 volume.",
			"Removed 1 network.", "Purged the build cache (1.5GB).",
		} {
			if !strings.Contains(out.String(), line) {
				t.Errorf("output is missing %q:\n%s", line, out.String())
			}
		}
	})

	t.Run("removes only what is chosen", func(t *testing.T) {
		r := fakeDocker(false)
		var titles []string
		var offered [][]option
		p := prompts{
			choose: func(title string, opts []option) ([]string, error) {
				titles = append(titles, title)
				offered = append(offered, opts)
				if strings.Contains(title, "containers") {
					return []string{"c2"}, nil
				}
				return nil, nil
			},
			confirm: func(string) (bool, error) { return false, nil },
		}
		c, out, _ := newTestCleaner(r, p)
		if err := c.clean(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		if len(titles) != 4 {
			t.Fatalf("prompted %d times, want 4: %q", len(titles), titles)
		}
		// Columns are padded so the options line up.
		wantLabel := "web  nginx:latest  running  2 hours ago"
		if got := offered[0][0].label; got != wantLabel {
			t.Errorf("label = %q, want %q", got, wantLabel)
		}
		if got := offered[1][2].label; got != "<none> (i3)   80MB   5 weeks ago" {
			t.Errorf("untagged image label = %q", got)
		}
		want := []string{"docker container rm --force c2"}
		if got := removals(r); !slices.Equal(got, want) {
			t.Errorf("ran %q, want %q", got, want)
		}
		for _, line := range []string{"Kept all images.", "Kept the build cache."} {
			if !strings.Contains(out.String(), line) {
				t.Errorf("output is missing %q:\n%s", line, out.String())
			}
		}
	})

	t.Run("stops at a cancelled prompt", func(t *testing.T) {
		r := fakeDocker(false)
		p := noPrompts()
		p.choose = func(string, []option) ([]string, error) {
			return nil, huh.ErrUserAborted
		}
		c, out, _ := newTestCleaner(r, p)
		if err := c.clean(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		if got := removals(r); len(got) != 0 {
			t.Errorf("ran %q, want nothing", got)
		}
		if !strings.Contains(out.String(), "Cancelled.") {
			t.Errorf("output = %q", out.String())
		}
	})

	t.Run("reports when there is nothing to clean", func(t *testing.T) {
		c, out, _ := newTestCleaner(fakeDocker(true), noPrompts())
		if err := c.clean(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		for _, line := range []string{
			"No containers.", "No images.", "No volumes.", "No networks.",
			"No build cache.",
		} {
			if !strings.Contains(out.String(), line) {
				t.Errorf("output is missing %q:\n%s", line, out.String())
			}
		}
	})

	t.Run("keeps going past a failed removal and exits non-zero", func(t *testing.T) {
		r := fakeDocker(false, "docker volume rm pgdata")
		c, out, errOut := newTestCleaner(r, noPrompts())
		if err := c.clean(t.Context(), true); !errors.Is(err, cmdutil.ErrReported) {
			t.Fatalf("err = %v, want ErrReported", err)
		}
		want := "Failed to remove volume 'pgdata' (is a container still using it?)."
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("stderr = %q", errOut.String())
		}
		if !strings.Contains(out.String(), "Removed 0 volumes.") {
			t.Errorf("output = %q", out.String())
		}
		if !slices.Contains(removals(r), "docker builder prune --all --force") {
			t.Error("build cache was not purged after the failure")
		}
	})
}

func TestList(t *testing.T) {
	var out bytes.Buffer
	if err := list(t.Context(), fakeDocker(false), &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Containers (2)",
		"  NAME  IMAGE         STATE    CREATED",
		"  web   nginx:latest  running  2 hours ago",
		"Images (3)",
		"Volumes (1)",
		"Networks (1)",
		"Build cache: 1.5GB",
	} {
		if !strings.Contains(out.String(), want+"\n") {
			t.Errorf("output is missing %q:\n%s", want, out.String())
		}
	}
}
