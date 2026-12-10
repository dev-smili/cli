# Contributing

Thanks for your interest in improving `smili`! We welcome all contributions, whether it's a typo fix, a bug report, or a shiny new command. This guide walks you through the contributor lifecycle, from setting up your environment to getting a pull request merged.

## AI Usage Policy

The use of AI tools (ChatGPT, Claude, Copilot, etc.) is encouraged. That said, everything you submit is your responsibility:

- **Review, understand, and validate everything** — AI-generated code should be read, understood, and tested before submission. If you can't explain it, don't submit it.
- **AI-written PR descriptions and review comments are fine** — but keep them concise, and remember it's still your job to read and sign off on them. Anything you post goes out under your name, so make sure it's accurate and says what you mean.

## Before you start

- **Check existing work** — Is there an open issue or PR discussing the change you want to make? Please consider joining that discussion first.
- **Open an issue for larger changes** — For anything beyond a small fix, opening an issue first lets us align on the approach before you invest your time.

## 1. Setup

`smili` is written in [Go][go] and released as a standalone binary; the npm packages that ship it live in [`npm/`](./npm). Every tool used to build, test, and release it (Go, Node, [GoReleaser][goreleaser], [golangci-lint][golangci-lint], [Biome][biome], [Task][task], and the GitHub CLI) is pinned in [`mise.toml`](./mise.toml) and installed by [mise][mise]. There are two ways to get set up.

### Option A: Devcontainer (recommended)

The repo ships a devcontainer with mise preconfigured. Open the folder in VS Code and choose **Reopen in Container**; the tools are installed for you when the container starts.

### Option B: Manual setup

[Install mise][mise-install], then install the tools from the repo root:

```bash
mise install
```

## 2. Making changes

Once you're set up, here's what to keep in mind as you work:

- **Code style**: Go code is formatted (gofumpt) and linted by [golangci-lint][golangci-lint], configured in [`.golangci.yaml`](./.golangci.yaml); everything else is formatted and linted by [Biome][biome].
- **Tests**: Add or update tests for your changes and keep them passing. Go tests live alongside the code in `*_test.go` files; the npm launcher's tests are in [`npm/smili.test.mjs`](./npm/smili.test.mjs). Run them all with `task test`.
- **Commands**: Each command group lives in its own package under [`internal/commands/`](./internal/commands) and runs external programs through `execx.Runner`, so tests can use the fake in `execx/execxtest` instead of spawning real processes.

<br>

> [!NOTE]
> Run `task check` to format and lint (fixing what it can) and `task test` to run the tests. `task ci` runs CI's format and lint checks without changing any files, including linting for macOS and Windows. Run `task --list` to see every task.

Beyond the checks above, a couple of habits keep day-to-day work smooth:

- **Documentation**: Update the [README](./README.md) if you add or change a command.
- **Run from source**: Run the CLI from source while you work with `go run ./cmd/smili <command>` (or `task smili -- <command>`):

  ```bash
  go run ./cmd/smili git clean       # run a subcommand from source
  go run ./cmd/smili port stop 5173  # or any other subcommand + args
  ```

- **Release builds**: `task build:npm` builds every platform's binary and the npm packages into `dist/`, the same way a release does.

## 3. Submitting changes (Pull Requests)

Changes land on `main` through squash-merged pull requests, so the PR — NOT your branch history — is what matters. The typical flow:

- **Work on a feature branch** — Commit however and as often as you like; local commit messages are never inspected and get squashed away on merge.
- **Open a pull request when you're ready to merge** — Before opening, make sure `task check` and `task test` pass locally. Because PRs are squash-merged, the PR itself must follow a few rules:
  - **Title** — Must follow [Conventional Commits][conventional-commits], enforced by CI. For example:

    ```
    feat: add port stop --dry-run flag
    fix: handle missing upstream in git clean
    ```

  - **Description** — Becomes the commit message on `main`, so treat it as the intended commit body: explain what changed and why. Keep it clean and self-contained — use PR comments, not the description, for discussion, questions, and review back-and-forth.
  - **Links** — Reference any related issues or PRs.
- **Final review, then squash-merge** — Once CI checks pass and the PR is reviewed, it's squash-merged into `main` — the title becomes the commit and the description its message.

<br>

> [!NOTE]
> Each PR should generally be a single logical change to the codebase, as this keeps review focused and the history clean. If your work is incomplete or you'd like early feedback, open a **draft PR** to start the discussion before requesting a merge.

## Releasing changes

Merging a PR into `main` does **not** publish a release — it just lands your change. Publishing an actual version release is a separate manual step owned by the project maintainers, so as a contributor there's nothing extra you need to do here.

Releases are cut by running the [`Release`](./.github/workflows/release.yaml) workflow from the Actions tab. It:

1. Runs CI.
2. Resolves the next version from the merged PR titles with [release-drafter](./.github/release-drafter.yaml) and drafts a GitHub Release.
3. Builds every platform's binary with [GoReleaser](./.goreleaser.yaml), attaches the archives and `checksums.txt` to the draft, and builds the npm packages: `@dev-smili/cli` plus one `@dev-smili/cli-<os>-<arch>` package per binary, which npm installs as an optional dependency only on matching machines.
4. Waits for approval of the `production` environment, then attests the archives, publishes the npm packages with OIDC provenance, and publishes the GitHub Release.

[go]: https://go.dev/
[goreleaser]: https://goreleaser.com/
[golangci-lint]: https://golangci-lint.run/
[mise]: https://mise.jdx.dev/
[mise-install]: https://mise.jdx.dev/getting-started.html
[task]: https://taskfile.dev/
[biome]: https://biomejs.dev/
[conventional-commits]: https://www.conventionalcommits.org/
