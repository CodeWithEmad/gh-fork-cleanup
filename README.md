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

![demo](https://github.com/user-attachments/assets/baed39c4-ee95-4b23-961d-520b233247fc)

## Features

- 🔍 Detects and warns about forks with open pull requests
- 🧾 Lists the merged and closed pull requests made from each fork
- 🔄 Shows commit comparison with parent repository, highlighting commits that exist only in your fork
- 📦 Identifies archived repositories
- 📅 Shows last update time for each fork
- ✨ Interactive yes/no prompts for each repository
- 🔒 Asks for confirmation before deleting, using GitHub CLI
- 🌐 Open fork URLs directly in your browser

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

The extension will:

1. Show a loading spinner while fetching your forks
2. Check for any pull requests from your forks
3. List all your forked repositories with their last update times
4. Warn you about forks that have open pull requests
5. Ask if you want to delete each fork
6. Check every branch of a fork you chose to delete, and ask again if it has commits the parent does not have
7. Process your choice (delete or skip), or quit with `q`
8. Show how many forks were deleted and skipped

## Development

1. Fork and clone the repository

    ```bash
    gh repo fork CodeWithEmad/gh-fork-cleanup # or just use Github website
    git@github.com:YOUR_USERNAME/gh-fork-cleanup.git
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

The entry point is `main.go`. [`internal/github`](internal/github) talks to GitHub, and
[`internal/cleanup`](internal/cleanup) holds the command, prompts and output.

and enjoy hacking!

## Contributing

Contributions are welcome! Feel free to open issues or submit pull requests.

## License

MIT License - feel free to use and modify this code for your own projects. The software is provided
"as is", without warranty of any kind and without liability, as set out in [LICENSE](LICENSE).
