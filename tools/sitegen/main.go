// Command sitegen builds smili's website into dist/site: the files in docs/,
// with the command reference generated into index.html from the same text
// that `smili <command> --help` shows.
//
// Run it from the repository root with `task docs`, or `task docs:serve` to
// preview the site with a local web server. The Pages workflow runs it
// to publish the site.
package main

import (
	"flag"
	"fmt"
	"html"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/dev-smili/cli/internal/cli"
	"github.com/dev-smili/cli/internal/execx"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	srcDir = "docs"
	outDir = "dist/site"
	// page is the built page that the generated HTML goes into.
	page = outDir + "/index.html"
	// The markers in the page that are replaced, at their indent.
	linksMarker     = "<!-- sitegen: command links -->"
	referenceMarker = "<!-- sitegen: command reference -->"
)

func main() {
	serveAddr := flag.String("serve", "",
		"Serve the site at this address (e.g. localhost:8080), rebuilding it "+
			"on each page load")
	flag.Parse()

	if *serveAddr != "" {
		if err := serve(*serveAddr); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "sitegen: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if err := build(); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "sitegen: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Built the website into %s.\n", outDir)
}

// serve serves dist/site for previewing. Each page load rebuilds the site, so
// edits in docs/ show up on refresh; changes to the commands' help text need
// a restart, since they are compiled in.
func serve(addr string) error {
	if err := build(); err != nil {
		return err
	}
	var mu sync.Mutex
	files := http.FileServer(http.Dir(outDir))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/" || strings.HasSuffix(r.URL.Path, ".html") {
			if err := build(); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		// Always fetch the latest files rather than a cached copy.
		w.Header().Set("Cache-Control", "no-store")
		files.ServeHTTP(w, r)
	})
	fmt.Printf("Previewing the website at http://%s (Ctrl+C to stop).\n", addr)
	server := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return server.ListenAndServe()
}

func build() error {
	if err := os.RemoveAll(outDir); err != nil {
		return err
	}
	if err := os.CopyFS(outDir, os.DirFS(srcDir)); err != nil {
		return err
	}
	src, err := os.ReadFile(page)
	if err != nil {
		return err
	}
	cmds := commands(cli.NewRootCommand("", execx.System{}))
	out := string(src)
	for marker, render := range map[string]func([]*cobra.Command, string) string{
		linksMarker:     links,
		referenceMarker: reference,
	} {
		if out, err = replaceMarker(out, marker, cmds, render); err != nil {
			return err
		}
	}
	//nolint:gosec // G703: page is a constant path; the site is public
	return os.WriteFile(page, []byte(out), 0o644)
}

// replaceMarker replaces the line holding marker with what render returns,
// indented like the marker.
func replaceMarker(
	page, marker string, cmds []*cobra.Command,
	render func([]*cobra.Command, string) string,
) (string, error) {
	i := strings.Index(page, marker)
	if i < 0 {
		return "", fmt.Errorf("%s/index.html is missing the marker %q", srcDir, marker)
	}
	lineStart := strings.LastIndex(page[:i], "\n") + 1
	indent := page[lineStart:i]
	end := i + len(marker) + 1 // and its newline
	return page[:lineStart] + render(cmds, indent) + page[end:], nil
}

// commands returns every runnable command, in the order help lists them.
func commands(root *cobra.Command) []*cobra.Command {
	var cmds []*cobra.Command
	for _, group := range visible(root) {
		cmds = append(cmds, visible(group)...)
	}
	return cmds
}

// links renders the sidebar's list of commands.
func links(cmds []*cobra.Command, indent string) string {
	b := &writer{indent: indent}
	b.line(0, `<ul>`)
	for _, cmd := range cmds {
		name := strings.TrimPrefix(cmd.CommandPath(), "smili ")
		b.line(1, `<li><a href="#%s">%s</a></li>`, commandID(cmd), esc(name))
	}
	b.line(0, `</ul>`)
	return b.String()
}

// reference renders the documentation for every command.
func reference(cmds []*cobra.Command, indent string) string {
	b := &writer{indent: indent}
	for _, cmd := range cmds {
		command(b, cmd)
	}
	return b.String()
}

// commandID is a command's anchor on the page, e.g. "docker-clean".
func commandID(cmd *cobra.Command) string {
	return strings.ReplaceAll(strings.TrimPrefix(cmd.CommandPath(), "smili "), " ", "-")
}

func command(b *writer, cmd *cobra.Command) {
	id := commandID(cmd)
	usage := cmd.CommandPath()
	if _, args, ok := strings.Cut(cmd.Use, " "); ok {
		usage += " " + args
	}
	b.line(0, `<section class="command">`)
	b.line(1, `<h3 id="%s"><code>%s</code></h3>`, id, esc(usage))
	text := cmd.Long
	if text == "" {
		text = cmd.Short + "."
	}
	for _, l := range strings.Split(longHTML(text), "\n") {
		b.line(1, "%s", l)
	}
	flagTable(b, cmd)
	b.line(0, `</section>`)
}

func flagTable(b *writer, cmd *cobra.Command) {
	var rows []string
	cmd.LocalNonPersistentFlags().VisitAll(func(f *pflag.Flag) {
		if f.Hidden || f.Name == "help" {
			return
		}
		name, usage := pflag.UnquoteUsage(f)
		flagText := "--" + f.Name
		if name != "" {
			flagText += " " + name
		}
		if def := f.DefValue; def != "" && def != "false" && def != "0" {
			usage += " (default " + def + ")"
		}
		rows = append(rows, fmt.Sprintf("<tr><td><code>%s</code></td><td>%s</td></tr>",
			esc(flagText), inline(usage)))
	})
	if len(rows) == 0 {
		return
	}
	b.line(1, `<table class="flags">`)
	b.line(2, `<tr><th>Flag</th><th>Description</th></tr>`)
	for _, r := range rows {
		b.line(2, "%s", r)
	}
	b.line(1, `</table>`)
}

// longHTML turns help text into paragraphs, with indented lines (examples)
// as code blocks.
func longHTML(text string) string {
	var out []string
	var para []string
	var code []string
	flushPara := func() {
		if len(para) > 0 {
			out = append(out, "<p>"+inline(strings.Join(para, " "))+"</p>")
			para = nil
		}
	}
	flushCode := func() {
		if len(code) > 0 {
			out = append(out, "<pre><code>"+esc(strings.Join(code, "\n"))+"</code></pre>")
			code = nil
		}
	}
	for l := range strings.Lines(text) {
		l = strings.TrimRight(l, "\n")
		switch {
		case strings.TrimSpace(l) == "":
			flushPara()
			flushCode()
		case strings.HasPrefix(l, "  "):
			flushPara()
			code = append(code, strings.TrimSpace(l))
		default:
			flushCode()
			para = append(para, l)
		}
	}
	flushPara()
	flushCode()
	return strings.Join(out, "\n")
}

var backticks = regexp.MustCompile("`([^`]+)`")

// inline escapes text and turns `quoted` spans into code.
func inline(s string) string {
	return backticks.ReplaceAllString(esc(s), "<code>$1</code>")
}

func esc(s string) string { return html.EscapeString(s) }

// visible returns the subcommands shown in help, without help itself.
func visible(cmd *cobra.Command) []*cobra.Command {
	var cmds []*cobra.Command
	for _, c := range cmd.Commands() {
		if c.IsAvailableCommand() && c.Name() != "help" {
			cmds = append(cmds, c)
		}
	}
	return cmds
}

// writer builds indented HTML lines.
type writer struct {
	strings.Builder
	indent string
}

func (b *writer) line(depth int, format string, args ...any) {
	b.WriteString(b.indent + strings.Repeat("  ", depth))
	_, _ = fmt.Fprintf(b, format, args...)
	b.WriteString("\n")
}
