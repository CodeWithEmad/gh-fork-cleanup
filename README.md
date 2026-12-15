# GitHub Fork Cleanup

![gh fork-cleanup: a robot gardener pruning dead git branches and keeping the green ones](assets/banner.jpg)

[![test](https://github.com/CodeWithEmad/gh-fork-cleanup/actions/workflows/test.yml/badge.svg)](https://github.com/CodeWithEmad/gh-fork-cleanup/actions/workflows/test.yml)
[![release](https://img.shields.io/github/v/release/CodeWithEmad/gh-fork-cleanup)](https://github.com/CodeWithEmad/gh-fork-cleanup/releases/latest)
[![Go version](https://img.shields.io/github/go-mod/go-version/CodeWithEmad/gh-fork-cleanup)](go.mod)
[![license](https://img.shields.io/github/license/CodeWithEmad/gh-fork-cleanup)](LICENSE)

🧹 A GitHub CLI extension that helps you clean up your forked repositories through an interactive interface.

> [!WARNING]
> **This tool permanently deletes repositories. Use it at your own risk.**
> Deleted forks usually cannot be restored. The built-in checks can miss things: they look at pull
> requests you opened and commits on branches, not at tags, releases, wikis, issues or settings.
> Review every fork before you delete it. You are solely responsible for what you delete. The authors
> are not liable for any lost data or damage, see the [License](LICENSE).

![demo](assets/demo.gif)

## Features

- 🔍 Detects and warns about forks with open pull requests
- 🧾 Lists the merged and closed pull requests made from each fork
- 🔄 Shows commit comparison with parent repository, highlighting commits that exist only in your fork
- 📦 Identifies archived repositories
- 📅 Shows last update time for each fork
- ✨ Interactive yes/no prompts for each repository, quit any time with `q`
- 🔒 Asks for confirmation before deleting, using GitHub CLI
- 🌐 Open a fork in your browser with `o`
- 📊 Ends with a count of deleted and skipped forks

## Installation

First, make sure you have the [GitHub CLI](https://cli.github.com/) installed and authenticated.

```bash
# Install the extension
gh extension install CodeWithEmad/gh-fork-cleanup
```

> [!IMPORTANT]
> Your GitHub token must have the `delete_repo` scope to delete forks. If you're using GitHub CLI's
> built-in authentication, ensure this scope is included. To add the scope to your existing token, run:
>
> ```bash
> gh auth refresh -h github.com -s delete_repo
> ```

## Usage

Simply run:

```bash
gh fork-cleanup [--force|-f | --skip-confirmation|-s] [--sort updated|pushed|prs|random] [--reverse|-r]
```

Options:

- `--force, -f`: Delete all forks that have no open pull request and no unpushed commit on any branch. They are listed first, and you confirm by typing how many there are. Cannot be combined with `--skip-confirmation`.
- `--sort`: Order of the forks: `updated` (default, newest first), `pushed` (last push first), `prs` (most open pull requests first) or `random`.
- `--reverse, -r`: Reverse that order. For example, `--sort pushed --reverse` starts with the forks you pushed to longest ago.
- `--skip-confirmation, -s`: Skip the extra confirmation step for forks with open pull requests or unpushed commits.

## Development

1. Fork and clone the repository

    ```bash
    gh repo fork CodeWithEmad/gh-fork-cleanup # or just use Github website
    git clone git@github.com:YOUR_USERNAME/gh-fork-cleanup.git
    ```

2. Make your changes to the code

3. Build the executable

    ```bash
    go build -o gh-fork-cleanup
    ```

4. Run the tests

    ```bash
    go test ./...
    ```

5. Lint and format with [golangci-lint](https://golangci-lint.run/docs/welcome/install/). CI runs the same checks on every pull request

    ```bash
    golangci-lint fmt
    golangci-lint run
    ```

To record the demo again, install [VHS](https://github.com/charmbracelet/vhs) and run
`go build -o gh-fork-cleanup && vhs assets/demo/demo.tape`. It uses made-up forks from
[`assets/demo/fake-gh`](assets/demo/fake-gh), never your account.

The entry point is `main.go`. [`internal/github`](internal/github) talks to GitHub, and
[`internal/cleanup`](internal/cleanup) holds the command, prompts and output.

## Contributing

Contributions are welcome! Feel free to open issues or submit pull requests.

## License

MIT License - feel free to use and modify this code for your own projects. The software is provided
"as is", without warranty of any kind and without liability, as set out in [LICENSE](LICENSE).
