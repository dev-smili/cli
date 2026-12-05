# smili

A small, dependency-light CLI of everyday developer utilities.

## Install

Run it on demand with `npx`:

```bash
npx @dev-smili/cli git clean
npx @dev-smili/cli port free 5173
npx @dev-smili/cli gh login
```

Or install it globally to get the `smili` binary:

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

## Contributions

Contributions are welcome! See [CONTRIBUTING.md](./CONTRIBUTING.md) for the development setup, workflow, and release process.
