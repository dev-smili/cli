# smili

A small, dependency-light CLI of everyday developer utilities.

## Install

Run it on demand with `npx`:

```bash
npx @dev-smili/cli clean-git
npx @dev-smili/cli free-port 5173
npx @dev-smili/cli login-gh
```

Or install it globally to get the `smili` binary:

```bash
npm install -g @dev-smili/cli
smili clean-git
smili free-port 5173
```

## Commands

| Command                          | Description                                                                   |
| -------------------------------- | ----------------------------------------------------------------------------- |
| `smili clean-git`                | Interactively remove local branches whose remote tracking branch was deleted. |
| `smili clean-git --force`        | Delete all stale branches without the interactive prompt.                     |
| `smili free-port <port>`         | Gracefully end (SIGTERM) any process on the given TCP port.                   |
| `smili free-port <port> --force` | Forcefully end (SIGKILL) any process on the given TCP port.                   |
| `smili login-gh`                 | Authenticate the GitHub CLI and configure Git credential integration.         |

## Contributions

Contributions are welcome! See [CONTRIBUTING.md](./CONTRIBUTING.md) for the development setup, workflow, and release process.
