package docker

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/dev-smili/cli/internal/execx"
	"github.com/dev-smili/cli/internal/str"
	"github.com/spf13/cobra"
)

const (
	keyring     = "/etc/apt/keyrings/docker.asc"
	sourcesFile = "/etc/apt/sources.list.d/docker.list"
)

// distros are the base distributions Docker publishes apt repositories for
// that this command supports.
var distros = []string{"debian", "ubuntu"}

// conflictingPackages are unofficial Docker packages that clash with Docker
// Engine: https://docs.docker.com/engine/install/debian/#uninstall-old-versions
var conflictingPackages = []string{
	"docker.io", "docker-doc", "docker-compose", "docker-compose-v2",
	"podman-docker", "containerd", "runc",
}

var dockerPackages = []string{
	"docker-ce", "docker-ce-cli", "containerd.io",
	"docker-buildx-plugin", "docker-compose-plugin",
}

// codenamePattern guards the release codename, which ends up in an apt
// sources file.
var codenamePattern = regexp.MustCompile(`^[a-z0-9]+$`)

// installSystem is what `docker install` needs to know about the machine.
type installSystem struct {
	goos   string
	isRoot bool
	// user is the account to add to the docker group.
	user     string
	readFile func(name string) ([]byte, error)
	// writeTemp writes content to a temporary file and returns its path and a
	// function that removes it.
	writeTemp func(content string) (string, func(), error)
}

// distroFunc asks the user which base distribution they run. It returns
// huh.ErrUserAborted when the user cancels.
type distroFunc func() (string, error)

const (
	installUsage = "install"
	installShort = "Install Docker Engine on Debian, Ubuntu and their derivatives"
	installLong  = `
		Install Docker Engine from Docker's apt repository on Debian, Ubuntu and
		distributions based on them (Linux Mint, Pop!_OS, WSL, ...).

		It removes conflicting unofficial packages (images, containers and
		volumes in /var/lib/docker are kept), adds Docker's repository and
		signing key, installs Docker Engine with the Buildx and Compose plugins,
		and adds you to the docker group. Commands run with sudo, which may ask
		for your password.

		The base distribution is read from /etc/os-release; you are asked for it
		when it can't be detected, or you can pass ` + "`--distro`" + `.
	`

	groupNote = `
		To use docker without sudo, log out and back in so that %s's new docker
		group membership applies (or run "newgrp docker" for the current shell).
	`

	checkNote = `
		Check that it works with:
		  docker run hello-world

		On systemd, Docker starts automatically. Otherwise, start it with:
		  sudo service docker start
	`
)

func newInstallCommand(
	r execx.Runner, sys installSystem, choose distroFunc,
) *cobra.Command {
	var distro string
	cmd := &cobra.Command{
		Use:   installUsage,
		Short: installShort,
		Long:  str.Dedent(installLong),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			i := installer{
				installSystem: sys, run: r, choose: choose, out: cmd.OutOrStdout(),
			}
			return i.install(cmd.Context(), distro)
		},
	}
	cmd.Flags().StringVar(&distro, "distro", "",
		"Base distribution, "+strings.Join(distros, " or ")+" (default: detected)")
	return cmd
}

type installer struct {
	installSystem
	run    execx.Runner
	choose distroFunc
	out    io.Writer
}

func (i installer) install(ctx context.Context, distro string) error {
	if i.goos != "linux" {
		return errors.New("docker install only supports Linux; on macOS and " +
			"Windows, install Docker Desktop: https://docs.docker.com/desktop/")
	}

	osRelease := i.osRelease()
	distro, err := i.resolveDistro(distro, osRelease)
	if errors.Is(err, huh.ErrUserAborted) {
		_, _ = fmt.Fprintln(i.out, "Cancelled.")
		return nil
	}
	if err != nil {
		return err
	}
	repo := "https://download.docker.com/linux/" + distro

	_, _ = fmt.Fprintf(i.out, "Installing Docker Engine for %s.\n", distro)

	i.step("Removing conflicting packages")
	for _, pkg := range conflictingPackages {
		if i.run.Quiet(ctx, "dpkg", "--status", pkg) == nil {
			if err := i.sudo(ctx, "apt-get", "remove", "--yes", pkg); err != nil {
				return fmt.Errorf("could not remove %s: %w", pkg, err)
			}
		}
	}

	i.step("Installing prerequisites")
	// Drop the repository from an earlier, possibly broken, run first so it
	// can't make apt-get update fail. docker.gpg is the key older scripts used.
	err = i.sudo(ctx, "rm", "-f", sourcesFile, "/etc/apt/keyrings/docker.gpg")
	if err != nil {
		return err
	}
	if err := i.sudo(ctx, "apt-get", "update"); err != nil {
		return fmt.Errorf("apt-get update failed: %w", err)
	}
	err = i.sudo(ctx, "apt-get", "install", "--yes", "ca-certificates", "curl")
	if err != nil {
		return fmt.Errorf("could not install prerequisites: %w", err)
	}

	i.step("Adding Docker's signing key")
	for _, args := range [][]string{
		{"install", "-m", "0755", "-d", "/etc/apt/keyrings"},
		{"curl", "-fsSL", repo + "/gpg", "-o", keyring},
		{"chmod", "a+r", keyring},
	} {
		if err := i.sudo(ctx, args...); err != nil {
			return fmt.Errorf("could not add Docker's signing key: %w", err)
		}
	}

	i.step("Adding Docker's apt repository")
	if err := i.addRepository(ctx, distro, repo, osRelease); err != nil {
		return err
	}

	i.step("Installing Docker Engine")
	if err := i.sudo(ctx, "apt-get", "update"); err != nil {
		return fmt.Errorf("apt-get update failed: %w", err)
	}
	args := append([]string{"apt-get", "install", "--yes"}, dockerPackages...)
	if err := i.sudo(ctx, args...); err != nil {
		return fmt.Errorf("could not install Docker Engine: %w", err)
	}

	addedToGroup, err := i.addToGroup(ctx)
	if err != nil {
		return err
	}
	i.printNextSteps(addedToGroup)
	return nil
}

// resolveDistro returns the --distro flag if given, the distribution in
// /etc/os-release if it is one of distros, or else asks the user.
func (i installer) resolveDistro(
	flag string, osRelease map[string]string,
) (string, error) {
	if flag != "" {
		if !slices.Contains(distros, flag) {
			return "", fmt.Errorf("unsupported --distro %q: use %s",
				flag, strings.Join(distros, " or "))
		}
		return flag, nil
	}
	if d := detectDistro(osRelease); d != "" {
		return d, nil
	}
	d, err := i.choose()
	if err != nil && !errors.Is(err, huh.ErrUserAborted) {
		return "", fmt.Errorf(
			"could not detect your distribution and could not ask for it "+
				"(use --distro): %w", err)
	}
	return d, err
}

// detectDistro returns the supported base distribution named by os-release,
// or "". Derivatives name their base in ID_LIKE: Linux Mint has "ubuntu
// debian", so ubuntu is checked first.
func detectDistro(osRelease map[string]string) string {
	ids := append([]string{osRelease["ID"]}, strings.Fields(osRelease["ID_LIKE"])...)
	for _, want := range []string{"ubuntu", "debian"} {
		if slices.Contains(ids, want) {
			return want
		}
	}
	return ""
}

// codename returns the release codename of the base distribution, which is
// what Docker's repository is organized by. Derivatives report their own in
// VERSION_CODENAME and the base's in UBUNTU_CODENAME or DEBIAN_CODENAME.
func codename(distro string, osRelease map[string]string) string {
	base := osRelease[strings.ToUpper(distro)+"_CODENAME"]
	if base != "" {
		return base
	}
	if detectDistro(osRelease) == distro {
		return osRelease["VERSION_CODENAME"]
	}
	return ""
}

func (i installer) addRepository(
	ctx context.Context, distro, repo string, osRelease map[string]string,
) error {
	name := codename(distro, osRelease)
	if name == "" {
		out, err := i.run.Output(ctx, "lsb_release", "-cs")
		if err != nil {
			return fmt.Errorf("could not find your %s release codename", distro)
		}
		name = strings.TrimSpace(out)
	}
	if !codenamePattern.MatchString(name) {
		return fmt.Errorf("unexpected release codename %q", name)
	}

	arch, err := i.run.Output(ctx, "dpkg", "--print-architecture")
	if err != nil {
		return fmt.Errorf("could not find the system architecture: %w", err)
	}
	arch = strings.TrimSpace(arch)

	_, _ = fmt.Fprintf(i.out, "Using the %s %s repository.\n", distro, name)
	line := fmt.Sprintf("deb [arch=%s signed-by=%s] %s %s stable\n",
		arch, keyring, repo, name)
	path, cleanup, err := i.writeTemp(line)
	if err != nil {
		return fmt.Errorf("could not write the repository entry: %w", err)
	}
	defer cleanup()
	if err := i.sudo(ctx, "install", "-m", "0644", path, sourcesFile); err != nil {
		return fmt.Errorf("could not add Docker's repository: %w", err)
	}
	return nil
}

// addToGroup adds the user to the docker group so they can run docker without
// sudo. It reports false when there is no user to add, such as when running
// as root.
func (i installer) addToGroup(ctx context.Context) (bool, error) {
	if i.user == "" || i.user == "root" {
		return false, nil
	}
	i.step(fmt.Sprintf("Adding %s to the docker group", i.user))
	if i.run.Quiet(ctx, "getent", "group", "docker") != nil {
		if err := i.sudo(ctx, "groupadd", "docker"); err != nil {
			return false, fmt.Errorf("could not create the docker group: %w", err)
		}
	}
	if err := i.sudo(ctx, "usermod", "-aG", "docker", i.user); err != nil {
		return false, fmt.Errorf("could not add %s to the docker group: %w", i.user, err)
	}
	return true, nil
}

func (i installer) printNextSteps(addedToGroup bool) {
	_, _ = fmt.Fprintln(i.out, "\nDocker Engine is installed.")
	if addedToGroup {
		_, _ = fmt.Fprintf(i.out, "\n"+str.Dedent(groupNote)+"\n", i.user)
	}
	_, _ = fmt.Fprint(i.out, "\n"+str.Dedent(checkNote)+"\n")
}

func (i installer) step(title string) {
	_, _ = fmt.Fprintf(i.out, "\n==> %s\n", title)
}

// sudo runs a command as root, through sudo unless smili already is root.
func (i installer) sudo(ctx context.Context, args ...string) error {
	if i.isRoot {
		return i.run.Interactive(ctx, args[0], args[1:]...)
	}
	return i.run.Interactive(ctx, "sudo", args...)
}

// osRelease reads the KEY=value pairs of /etc/os-release. A missing file
// gives an empty map, which leaves the distribution to be asked for.
func (i installer) osRelease() map[string]string {
	data, err := i.readFile("/etc/os-release")
	if err != nil {
		return map[string]string{}
	}
	return parseOSRelease(data)
}

func parseOSRelease(data []byte) map[string]string {
	vars := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(line, "#") {
			continue
		}
		vars[key] = strings.Trim(value, `"'`)
	}
	return vars
}

// targetUser is the user who ran smili, even when run with sudo.
func targetUser() string {
	if u := os.Getenv("SUDO_USER"); u != "" {
		return u
	}
	return os.Getenv("USER")
}

func writeTemp(content string) (path string, cleanup func(), err error) {
	f, err := os.CreateTemp("", "smili-docker-*.list")
	if err != nil {
		return "", nil, err
	}
	cleanup = func() { _ = os.Remove(f.Name()) }
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		cleanup()
		return "", nil, err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", nil, err
	}
	return f.Name(), cleanup, nil
}

func promptDistro() (string, error) {
	var distro string
	err := huh.NewSelect[string]().
		Title("Which distribution is your system based on?").
		Options(huh.NewOptions(distros...)...).
		Value(&distro).
		Run()
	return distro, err
}
