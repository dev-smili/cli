package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/charmbracelet/huh"
	"github.com/dev-smili/cli/internal/cmdutil"
	"github.com/dev-smili/cli/internal/execx"
	"github.com/dev-smili/cli/internal/str"
	"github.com/spf13/cobra"
)

var errNoDocker = errors.New(
	"could not reach Docker: make sure it is installed and the daemon is running",
)

// resource is one container, image, volume or network.
type resource struct {
	// ref is what docker commands use to refer to it, e.g. a container ID.
	ref string
	// cols are the columns shown for it; the first is its name.
	cols []string
	// running is set for containers that are running.
	running bool
}

func (r resource) name() string { return r.cols[0] }

// kind is one category of Docker resource.
type kind struct {
	singular, plural string
	header           []string
	list             func(ctx context.Context, r execx.Runner) ([]resource, error)
	// remove deletes the chosen resources and reports whether each worked,
	// in order.
	remove func(ctx context.Context, r execx.Runner, chosen []resource) []error
}

// kinds lists every category in the order they are cleaned: containers first,
// since they hold on to images, volumes and networks.
var kinds = []kind{
	{
		singular: "container", plural: "containers",
		header: []string{"NAME", "IMAGE", "STATE", "CREATED"},
		list:   listContainers,
		remove: removeContainers,
	},
	{
		singular: "image", plural: "images",
		header: []string{"IMAGE", "SIZE", "CREATED"},
		list:   listImages,
		remove: removeEach("image", "rm"),
	},
	{
		singular: "volume", plural: "volumes",
		header: []string{"NAME", "DRIVER"},
		list:   listVolumes,
		remove: removeEach("volume", "rm"),
	},
	{
		singular: "network", plural: "networks",
		header: []string{"NAME", "DRIVER", "SCOPE"},
		list:   listNetworks,
		remove: removeEach("network", "rm"),
	},
}

// rows runs a docker command whose --format prints tab-separated fields, and
// returns the fields of each non-empty line.
func rows(
	ctx context.Context, r execx.Runner, args ...string,
) ([][]string, error) {
	out, err := r.Output(ctx, "docker", args...)
	if err != nil {
		return nil, err
	}
	var result [][]string
	for line := range strings.Lines(out) {
		line = strings.TrimRight(line, "\r\n")
		if line != "" {
			result = append(result, strings.Split(line, "\t"))
		}
	}
	return result, nil
}

func listContainers(ctx context.Context, r execx.Runner) ([]resource, error) {
	lines, err := rows(ctx, r, "container", "ls", "--all", "--format",
		"{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.State}}\t{{.RunningFor}}")
	if err != nil {
		return nil, err
	}
	var res []resource
	for _, f := range lines {
		if len(f) < 5 {
			continue
		}
		res = append(res, resource{
			ref: f[0], cols: f[1:5], running: f[3] == "running",
		})
	}
	return res, nil
}

func listImages(ctx context.Context, r execx.Runner) ([]resource, error) {
	lines, err := rows(ctx, r, "image", "ls", "--format",
		"{{.ID}}\t{{.Repository}}\t{{.Tag}}\t{{.Size}}\t{{.CreatedSince}}")
	if err != nil {
		return nil, err
	}
	var res []resource
	seen := map[string]bool{}
	for _, f := range lines {
		if len(f) < 5 {
			continue
		}
		// Tagged images are removed by tag, so removing one of an image's
		// tags leaves the others; untagged ones can only be named by ID.
		ref, label := f[1]+":"+f[2], f[1]+":"+f[2]
		if f[1] == "<none>" || f[2] == "<none>" {
			ref, label = f[0], "<none> ("+f[0]+")"
		}
		if seen[ref] {
			continue
		}
		seen[ref] = true
		res = append(res, resource{ref: ref, cols: []string{label, f[3], f[4]}})
	}
	return res, nil
}

func listVolumes(ctx context.Context, r execx.Runner) ([]resource, error) {
	lines, err := rows(ctx, r, "volume", "ls", "--format",
		"{{.Name}}\t{{.Driver}}")
	if err != nil {
		return nil, err
	}
	var res []resource
	for _, f := range lines {
		if len(f) < 2 {
			continue
		}
		res = append(res, resource{ref: f[0], cols: f[:2]})
	}
	return res, nil
}

// listNetworks returns only user-created networks: Docker's built-in bridge,
// host and none networks can't be removed.
func listNetworks(ctx context.Context, r execx.Runner) ([]resource, error) {
	lines, err := rows(ctx, r, "network", "ls", "--filter", "type=custom",
		"--format", "{{.ID}}\t{{.Name}}\t{{.Driver}}\t{{.Scope}}")
	if err != nil {
		return nil, err
	}
	var res []resource
	for _, f := range lines {
		if len(f) < 4 {
			continue
		}
		res = append(res, resource{ref: f[0], cols: f[1:4]})
	}
	return res, nil
}

// removeContainers stops the running containers together, so their shutdowns
// overlap, then removes each container.
func removeContainers(
	ctx context.Context, r execx.Runner, chosen []resource,
) []error {
	var running []string
	for _, c := range chosen {
		if c.running {
			running = append(running, c.ref)
		}
	}
	if len(running) > 0 {
		// A container that fails to stop is still force-removed below.
		_ = r.Quiet(ctx, "docker", append([]string{"container", "stop"}, running...)...)
	}
	errs := make([]error, len(chosen))
	for i, c := range chosen {
		errs[i] = r.Quiet(ctx, "docker", "container", "rm", "--force", c.ref)
	}
	return errs
}

// removeEach returns a remover that runs `docker <object> <verb> <ref>` for
// each resource.
func removeEach(object, verb string) func(
	context.Context, execx.Runner, []resource,
) []error {
	return func(ctx context.Context, r execx.Runner, chosen []resource) []error {
		errs := make([]error, len(chosen))
		for i, c := range chosen {
			errs[i] = r.Quiet(ctx, "docker", object, verb, c.ref)
		}
		return errs
	}
}

// buildCacheSize returns the size of the build cache as Docker prints it, or
// "" when the cache is empty.
func buildCacheSize(ctx context.Context, r execx.Runner) string {
	lines, err := rows(ctx, r, "system", "df", "--format", "{{.Type}}\t{{.Size}}")
	if err != nil {
		return ""
	}
	for _, f := range lines {
		if len(f) == 2 && f[0] == "Build Cache" {
			if f[1] == "0B" || f[1] == "0" {
				return ""
			}
			return f[1]
		}
	}
	return ""
}

// align pads each column to the width of its widest cell, so rows line up
// when shown as prompt options.
func align(table [][]string) []string {
	var widths []int
	for _, row := range table {
		for i, cell := range row {
			if i >= len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], len(cell))
		}
	}
	lines := make([]string, len(table))
	for i, row := range table {
		var b strings.Builder
		for j, cell := range row {
			if j == len(row)-1 {
				b.WriteString(cell)
			} else {
				fmt.Fprintf(&b, "%-*s  ", widths[j], cell)
			}
		}
		lines[i] = b.String()
	}
	return lines
}

// option is one choice in the cleanup prompt.
type option struct {
	label string
	ref   string
}

// prompts asks the user what to clean. Each returns huh.ErrUserAborted when
// the user cancels.
type prompts struct {
	// choose asks which options to remove and returns the chosen refs.
	choose func(title string, options []option) ([]string, error)
	// confirm asks a yes/no question.
	confirm func(title string) (bool, error)
}

const (
	cleanUsage = "clean"
	cleanShort = "Remove Docker containers, images, volumes, networks and build cache"
	cleanLong  = `
		Remove Docker containers, images, volumes, networks and build cache.

		For each kind of resource you choose what to remove; everything starts
		out selected. Running containers are stopped before they are removed.
		Images, volumes and networks still used by a container you keep are
		left alone.

		Use ` + "`--force`" + ` to remove everything without prompting, for a clean
		slate.
	`

	listUsage = "list"
	listShort = "List Docker containers, images, volumes, networks and build cache"
)

func newCleanCommand(r execx.Runner, p prompts) *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   cleanUsage,
		Short: cleanShort,
		Long:  str.Dedent(cleanLong),
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c := cleaner{
				run: r, prompts: p,
				out: cmd.OutOrStdout(), errOut: cmd.ErrOrStderr(),
			}
			return c.clean(cmd.Context(), force)
		},
	}
	cmd.Flags().BoolVar(
		&force, "force", false, "Remove everything without prompting",
	)
	return cmd
}

type cleaner struct {
	run execx.Runner
	prompts
	out    io.Writer
	errOut io.Writer
}

// errCancelled stops the cleanup when the user cancels a prompt.
var errCancelled = errors.New("cancelled")

func (c cleaner) clean(ctx context.Context, force bool) error {
	if err := c.run.Quiet(ctx, "docker", "info"); err != nil {
		return errNoDocker
	}

	failed := false
	for _, k := range kinds {
		ok, err := c.cleanKind(ctx, k, force)
		if errors.Is(err, errCancelled) {
			_, _ = fmt.Fprintln(c.out, "Cancelled.")
			return nil
		}
		if err != nil {
			return err
		}
		failed = failed || !ok
	}

	ok, err := c.cleanBuildCache(ctx, force)
	if errors.Is(err, errCancelled) {
		_, _ = fmt.Fprintln(c.out, "Cancelled.")
		return nil
	}
	if err != nil {
		return err
	}
	if failed || !ok {
		return cmdutil.ErrReported
	}
	return nil
}

// cleanKind removes the resources of one kind that the user picks, or all of
// them with force. It reports false when any removal failed.
func (c cleaner) cleanKind(ctx context.Context, k kind, force bool) (bool, error) {
	all, err := k.list(ctx, c.run)
	if err != nil {
		return false, fmt.Errorf("could not list %s: %w", k.plural, err)
	}
	if len(all) == 0 {
		_, _ = fmt.Fprintf(c.out, "No %s.\n", k.plural)
		return true, nil
	}

	chosen := all
	if !force {
		chosen, err = c.pick(k, all)
		if err != nil {
			return false, err
		}
		if len(chosen) == 0 {
			_, _ = fmt.Fprintf(c.out, "Kept all %s.\n", k.plural)
			return true, nil
		}
	}

	errs := k.remove(ctx, c.run, chosen)
	removed := 0
	for i, err := range errs {
		if err != nil {
			_, _ = fmt.Fprintf(c.errOut, "Failed to remove %s '%s'%s.\n",
				k.singular, chosen[i].name(), inUseHint(k))
			continue
		}
		removed++
	}
	_, _ = fmt.Fprintf(c.out, "Removed %s.\n", plural(removed, k.singular, k.plural))
	return removed == len(chosen), nil
}

// inUseHint explains the usual reason an image, volume or network can't be
// removed.
func inUseHint(k kind) string {
	if k.singular == "container" {
		return ""
	}
	return " (is a container still using it?)"
}

func (c cleaner) pick(k kind, all []resource) ([]resource, error) {
	table := make([][]string, len(all))
	for i, res := range all {
		table[i] = res.cols
	}
	labels := align(table)
	options := make([]option, len(all))
	for i, res := range all {
		options[i] = option{label: labels[i], ref: res.ref}
	}

	title := fmt.Sprintf("Select %s to remove (space to toggle, enter to confirm):",
		k.plural)
	refs, err := c.choose(title, options)
	if errors.Is(err, huh.ErrUserAborted) {
		return nil, errCancelled
	}
	if err != nil {
		return nil, fmt.Errorf(
			"could not show the %s prompt (use --force to skip it): %w", k.plural, err,
		)
	}

	var chosen []resource
	for _, res := range all {
		if slices.Contains(refs, res.ref) {
			chosen = append(chosen, res)
		}
	}
	return chosen, nil
}

func (c cleaner) cleanBuildCache(ctx context.Context, force bool) (bool, error) {
	size := buildCacheSize(ctx, c.run)
	if size == "" {
		_, _ = fmt.Fprintln(c.out, "No build cache.")
		return true, nil
	}
	if !force {
		yes, err := c.confirm(fmt.Sprintf("Purge the build cache (%s)?", size))
		if errors.Is(err, huh.ErrUserAborted) {
			return false, errCancelled
		}
		if err != nil {
			return false, fmt.Errorf("could not show the build cache prompt: %w", err)
		}
		if !yes {
			_, _ = fmt.Fprintln(c.out, "Kept the build cache.")
			return true, nil
		}
	}
	err := c.run.Quiet(ctx, "docker", "builder", "prune", "--all", "--force")
	if err != nil {
		_, _ = fmt.Fprintln(c.errOut, "Failed to purge the build cache.")
		return false, nil
	}
	_, _ = fmt.Fprintf(c.out, "Purged the build cache (%s).\n", size)
	return true, nil
}

func promptResources(title string, options []option) ([]string, error) {
	opts := make([]huh.Option[string], len(options))
	selected := make([]string, len(options))
	for i, o := range options {
		opts[i] = huh.NewOption(o.label, o.ref)
		selected[i] = o.ref
	}
	field := huh.NewMultiSelect[string]().
		Title(title).
		Options(opts...).
		Value(&selected)
	// Long lists scroll rather than running off the screen.
	if len(options) > 15 {
		field.Height(18)
	}
	err := field.Run()
	return selected, err
}

func promptConfirm(title string) (bool, error) {
	var yes bool
	err := huh.NewConfirm().Title(title).Value(&yes).Run()
	return yes, err
}

func newListCommand(r execx.Runner) *cobra.Command {
	return &cobra.Command{
		Use:   listUsage,
		Short: listShort,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return list(cmd.Context(), r, cmd.OutOrStdout())
		},
	}
}

func list(ctx context.Context, r execx.Runner, out io.Writer) error {
	if err := r.Quiet(ctx, "docker", "info"); err != nil {
		return errNoDocker
	}
	for i, k := range kinds {
		all, err := k.list(ctx, r)
		if err != nil {
			return fmt.Errorf("could not list %s: %w", k.plural, err)
		}
		if i > 0 {
			_, _ = fmt.Fprintln(out)
		}
		title := strings.ToUpper(k.plural[:1]) + k.plural[1:]
		_, _ = fmt.Fprintf(out, "%s (%d)\n", title, len(all))
		if len(all) == 0 {
			continue
		}
		tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "  "+strings.Join(k.header, "\t"))
		for _, res := range all {
			_, _ = fmt.Fprintln(tw, "  "+strings.Join(res.cols, "\t"))
		}
		_ = tw.Flush()
	}
	size := buildCacheSize(ctx, r)
	if size == "" {
		size = "empty"
	}
	_, _ = fmt.Fprintf(out, "\nBuild cache: %s\n", size)
	return nil
}
