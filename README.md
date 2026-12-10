# smili

A small, dependency-light CLI of everyday developer utilities, shipped as a single binary.

## Install

### Standalone binary (no Node required)

Download the archive for your platform from the [latest release](https://github.com/dev-smili/cli/releases/latest), extract it, and put `smili` (or `smili.exe`) on your `PATH`. Builds are available for Linux, macOS, and Windows on x64 and arm64. For example, on Linux x64:

```bash
VERSION=3.0.0 # the release you want
curl -fsSL "https://github.com/dev-smili/cli/releases/download/v${VERSION}/smili_${VERSION}_linux_amd64.tar.gz" | tar -xz smili
sudo mv smili /usr/local/bin/
```

Each release includes a `checksums.txt` and [build provenance attestations](https://docs.github.com/actions/security-for-github-actions/using-artifact-attestations), which you can check with `gh attestation verify <archive> --repo dev-smili/cli`.

### mise

[mise](https://mise.jdx.dev/) can install the binary straight from the GitHub releases:

```bash
mise use -g github:dev-smili/cli
```

To pin it for a project instead, add it to the project's `mise.toml` and run `mise install`:

```toml
[tools]
"github:dev-smili/cli" = "3.0.0"
```

### npm

The npm package installs the same binary. Run it on demand with `npx`:

```bash
npx @dev-smili/cli git clean
npx @dev-smili/cli port free 5173
npx @dev-smili/cli gh login
```

Or install it globally to get the `smili` command:

```bash
npm install -g @dev-smili/cli
smili git clean
smili port free 5173
```

## Commands

| Command                          | Description                                                                   |
| -------------------------------- | ----------------------------------------------------------------------------- |
| `smili git clean`                | Interactively remove local branches whose remote tracking branch was deleted. |
| `smili git clean --force`        | Delete all stale branches without the interactive prompt.                     |
| `smili port free <port>`         | Gracefully end (SIGTERM) any process on the given TCP port.                   |
| `smili port free <port> --force` | Forcefully end (SIGKILL) any process on the given TCP port.                   |
| `smili gh login`                 | Authenticate the GitHub CLI and configure Git credential integration.         |

`smili` calls the tools it wraps, so `git clean` needs `git`, `gh login` needs the [GitHub CLI](https://cli.github.com/), and `port free` needs `lsof` on macOS and Linux (Windows uses the built-in `netstat` and `taskkill`).

## Contributions

Contributions are welcome! See [CONTRIBUTING.md](./CONTRIBUTING.md) for the development setup, workflow, and release process.
