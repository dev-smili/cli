package docker

import (
	"bytes"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/huh"
	"github.com/dev-smili/cli/internal/execx/execxtest"
)

const (
	ubuntuRelease = `PRETTY_NAME="Ubuntu 24.04.1 LTS"
ID=ubuntu
ID_LIKE=debian
VERSION_CODENAME=noble
UBUNTU_CODENAME=noble
`
	mintRelease = `NAME="Linux Mint"
ID=linuxmint
ID_LIKE="ubuntu debian"
VERSION_CODENAME=wilma
UBUNTU_CODENAME=noble
`
	debianRelease = `ID=debian
VERSION_CODENAME=bookworm
`
	fedoraRelease = `ID=fedora
VERSION_ID=41
`
)

type installTest struct {
	r       *execxtest.Fake
	i       installer
	out     *bytes.Buffer
	written string
}

// newInstallTest sets up an installer on Linux, not as root, for user "dev".
// installed lists the packages dpkg reports as installed.
func newInstallTest(osRelease string, installed ...string) *installTest {
	tt := &installTest{out: &bytes.Buffer{}}
	tt.r = &execxtest.Fake{Handler: func(c execxtest.Call) (string, error) {
		switch {
		case c.Name == "dpkg" && c.Args[0] == "--status":
			if !slices.Contains(installed, c.Args[1]) {
				return "", errors.New("not installed")
			}
		case c.String() == "dpkg --print-architecture":
			return "amd64\n", nil
		}
		return "", nil
	}}
	tt.i = installer{
		installSystem: installSystem{
			goos: "linux",
			user: "dev",
			readFile: func(string) ([]byte, error) {
				if osRelease == "" {
					return nil, fs.ErrNotExist
				}
				return []byte(osRelease), nil
			},
			writeTemp: func(content string) (string, func(), error) {
				tt.written = content
				return "/tmp/docker.list", func() {}, nil
			},
		},
		run: tt.r,
		choose: func() (string, error) {
			panic("prompt should not be shown")
		},
		out: tt.out,
	}
	return tt
}

// privileged returns the commands run through sudo.
func (tt *installTest) privileged() []string {
	var got []string
	for _, c := range tt.r.Calls {
		if c.Name == "sudo" {
			got = append(got, strings.Join(c.Args, " "))
		}
	}
	return got
}

func TestInstall(t *testing.T) {
	t.Run("installs Docker on Ubuntu", func(t *testing.T) {
		tt := newInstallTest(ubuntuRelease, "docker.io", "runc")
		if err := tt.i.install(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		want := []string{
			"apt-get remove --yes docker.io",
			"apt-get remove --yes runc",
			"rm -f /etc/apt/sources.list.d/docker.list /etc/apt/keyrings/docker.gpg",
			"apt-get update",
			"apt-get install --yes ca-certificates curl",
			"install -m 0755 -d /etc/apt/keyrings",
			"curl -fsSL https://download.docker.com/linux/ubuntu/gpg " +
				"-o /etc/apt/keyrings/docker.asc",
			"chmod a+r /etc/apt/keyrings/docker.asc",
			"install -m 0644 /tmp/docker.list /etc/apt/sources.list.d/docker.list",
			"apt-get update",
			"apt-get install --yes docker-ce docker-ce-cli containerd.io " +
				"docker-buildx-plugin docker-compose-plugin",
			"usermod -aG docker dev",
		}
		if got := tt.privileged(); !slices.Equal(got, want) {
			t.Errorf("ran:\n%s\nwant:\n%s",
				strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		wantRepo := "deb [arch=amd64 signed-by=/etc/apt/keyrings/docker.asc] " +
			"https://download.docker.com/linux/ubuntu noble stable\n"
		if tt.written != wantRepo {
			t.Errorf("repository entry = %q, want %q", tt.written, wantRepo)
		}
		if !strings.Contains(tt.out.String(), "log out and back in") {
			t.Errorf("output = %q", tt.out.String())
		}
	})

	t.Run("uses the Ubuntu codename on Linux Mint", func(t *testing.T) {
		tt := newInstallTest(mintRelease)
		if err := tt.i.install(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tt.written, "/linux/ubuntu noble stable") {
			t.Errorf("repository entry = %q", tt.written)
		}
	})

	t.Run("uses the Debian repository on Debian", func(t *testing.T) {
		tt := newInstallTest(debianRelease)
		if err := tt.i.install(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tt.written, "/linux/debian bookworm stable") {
			t.Errorf("repository entry = %q", tt.written)
		}
	})

	t.Run("asks for the distribution when it can't be detected", func(t *testing.T) {
		tt := newInstallTest("")
		tt.i.choose = func() (string, error) { return "debian", nil }
		tt.r.Handler = func(c execxtest.Call) (string, error) {
			if c.String() == "lsb_release -cs" {
				return "trixie\n", nil
			}
			if c.Name == "dpkg" && c.Args[0] == "--status" {
				return "", errors.New("not installed")
			}
			return "", nil
		}
		if err := tt.i.install(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tt.written, "/linux/debian trixie stable") {
			t.Errorf("repository entry = %q", tt.written)
		}
	})

	t.Run("does nothing when the prompt is cancelled", func(t *testing.T) {
		tt := newInstallTest(fedoraRelease)
		tt.i.choose = func() (string, error) { return "", huh.ErrUserAborted }
		if err := tt.i.install(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		if len(tt.r.Calls) != 0 {
			t.Errorf("ran %q, want nothing", tt.r.Commands())
		}
	})

	t.Run("--distro overrides detection", func(t *testing.T) {
		tt := newInstallTest(mintRelease)
		tt.i.choose = func() (string, error) { panic("not expected") }
		if err := tt.i.install(t.Context(), "nixos"); err == nil ||
			!strings.Contains(err.Error(), "unsupported --distro") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("runs commands directly as root and skips the group", func(t *testing.T) {
		tt := newInstallTest(ubuntuRelease)
		tt.i.isRoot = true
		tt.i.user = "root"
		if err := tt.i.install(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		for _, c := range tt.r.Calls {
			if c.Name == "sudo" || c.Name == "usermod" {
				t.Errorf("unexpected command %q", c.String())
			}
		}
	})

	t.Run("creates the docker group when it is missing", func(t *testing.T) {
		tt := newInstallTest(ubuntuRelease)
		handler := tt.r.Handler
		tt.r.Handler = func(c execxtest.Call) (string, error) {
			if c.String() == "getent group docker" {
				return "", errors.New("no such group")
			}
			return handler(c)
		}
		if err := tt.i.install(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(tt.privileged(), "groupadd docker") {
			t.Errorf("ran %q", tt.privileged())
		}
	})

	t.Run("rejects an unexpected codename", func(t *testing.T) {
		tt := newInstallTest("ID=debian\nVERSION_CODENAME=kali-rolling\n")
		err := tt.i.install(t.Context(), "")
		if err == nil || !strings.Contains(err.Error(), "unexpected release codename") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("refuses to run outside Linux", func(t *testing.T) {
		tt := newInstallTest(ubuntuRelease)
		tt.i.goos = "darwin"
		err := tt.i.install(t.Context(), "")
		if err == nil || !strings.Contains(err.Error(), "Docker Desktop") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestDetectDistro(t *testing.T) {
	for _, tc := range []struct{ osRelease, want string }{
		{ubuntuRelease, "ubuntu"},
		{mintRelease, "ubuntu"},
		{debianRelease, "debian"},
		{"ID=raspbian\nID_LIKE=debian\n", "debian"},
		{fedoraRelease, ""},
	} {
		got := detectDistro(parseOSRelease([]byte(tc.osRelease)))
		if got != tc.want {
			t.Errorf("detectDistro(%q) = %q, want %q", tc.osRelease, got, tc.want)
		}
	}
}
