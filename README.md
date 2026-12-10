# smili

A small, dependency-light CLI of everyday developer utilities, shipped as a single binary for Linux, macOS and Windows.

- `smili git clean`: remove local branches whose remote branch was deleted
- `smili port stop 5173`: stop whatever is listening on a port
- `smili docker clean`: choose which Docker containers, images, volumes and networks to remove
- `smili docker install`: install Docker Engine on Debian, Ubuntu and WSL
- `smili gh login`: sign in to the GitHub CLI and set up Git credentials

```bash
curl -fsSL https://dev-smili.github.io/cli/install.sh | sh
```

See the [documentation](https://dev-smili.github.io/cli/) for the other ways to install (Windows, mise, dev containers and npm) and the full command reference.

## Contributing

Contributions are welcome! For anything beyond a small fix, please open an issue first so we can agree on the approach.

- **Setup**: Open the repo in its dev container, or install [mise](https://mise.jdx.dev/) and run `mise install`. Every tool is pinned in [`mise.toml`](./mise.toml).
- **Develop**: `task smili -- <command>` runs smili from source, `task check` formats and lints, `task test` runs the tests, and `task docs:serve` previews the website at <http://localhost:8080>. `task --list` shows the rest.
- **Code**: Each command group is a package under [`internal/commands/`](./internal/commands). Commands run external programs through `execx.Runner`, so tests can use the fake in `execx/execxtest`. Help text lives in `…Usage`, `…Short` and `…Long` constants, and the website's command reference is generated from it.
- **Pull requests**: PRs are squash-merged, so the PR title must follow [Conventional Commits](https://www.conventionalcommits.org/) (`feat:`, `fix:` or `chore:`, checked by CI), and the description becomes the commit message.
- **AI tools**: Use them freely, but you are responsible for what you submit: read, understand and test it.
- **Releases**: Maintainers publish releases with the [Release](./.github/workflows/release.yaml) workflow, which publishes the GitHub Release, the npm packages and the website.
