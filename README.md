# gh-pr-since

A [GitHub CLI](https://cli.github.com/) extension. It shows what changed in a
pull request since you last reviewed it, without base-branch churn.

## The problem

You review a PR at some point in time. The author then makes changes and asks
for a re-review. You want to see only the new changes. A plain diff does not
give you this. The author may rebase, amend, squash, or add merge commits.
Each of these rewrites the commit graph. A naive "compare two commits" view
then shows base-branch churn that the author never wrote.

## How it works

The tool compares two trees that sit on the same base, so base churn cancels
out:

```
base_T      = merge-base(head_T, target)
base_now    = merge-base(head_now, target)
synthetic_T = merge-tree(--merge-base=base_T, base_now, head_T)
review_diff = diff(synthetic_T, head_now)
```

`head_T` is the PR head when you reviewed it. `head_now` is the current PR
head. `synthetic_T` replays the PR content at review time onto the current
base as one 3-way merge. The final diff then shows only the author's new work.

This method looks at trees, not commits. Merge commits, rebases, amends, and
squashes all rewrite the commit graph, but none of them change the tree. So
the tool is workflow-agnostic.

For background, see [this write-up on incremental review][gist].

[gist]: https://gist.github.com/thoughtpolice/9c45287550a56b2047c6311fbadebed2

## Install

```
gh extension install wschurman/gh-pr-since
```

Requirements: `git` 2.38 or newer, and an authenticated `gh`.

## Usage

Open the browser review view for the PR on the current branch:

```
gh pr-since
```

The PR number is optional. When you omit it, the tool infers it from the
current branch. You can also pass it directly:

```
gh pr-since 123
```

Print the incremental diff to stdout instead of opening a browser:

```
gh pr-since --non-interactive
```

### Flags

| Flag | Description |
| --- | --- |
| `--non-interactive` | Print the diff to stdout instead of serving a page. |
| `--repo owner/name` | Target repository. Requires an explicit `<pr>`. |
| `--remote name` | Git remote to fetch from. Default: the remote that matches the repository. |
| `--since SHA` | Head SHA at review time. Default: your last submitted review. |
| `--reviewer LOGIN` | Whose last review anchors the diff. Default: `@me`. |
| `--exclude GLOB` | Extra path glob to exclude. Repeatable. |
| `--port N` | Port for the browser view. Default: a random free port. |
| `--no-open` | Do not open a browser. |

By default the tool anchors the diff to your most recent submitted review. If
you have not reviewed the PR, pass `--since <sha>` with a past PR head commit.

The tool excludes common generated and lock files by default (for example
`package-lock.json`, `*.lock`, `go.sum`, `*.pb.go`). Use `--exclude` to add
more.

## Browser view

The browser view shows the incremental diff with syntax highlighting. It
picks a language from each file name and colors the code with GitHub's light
and dark palettes, following your system theme. Highlighting runs on the
server, so the page still loads no external resources. The PR title, the
`repo#number` reference, and every commit hash link to GitHub.

A sidebar lists the changed files as a collapsible tree, like GitHub. It
compresses single-child directory chains into one node, marks each file with
an add/modify/delete/rename icon, and shows a comment count per file. A filter
box at the top narrows the tree as you type.

### Inline review comments

The browser view places existing review comments next to the code they refer
to. It maps each comment exactly, never by guesswork:

- If the commented line still exists in the current head, the comment appears
  on that line. A moved line gets a "relocated" note.
- If the line was changed or deleted during the review period, the comment
  appears on the old (red) line with an "outdated" badge.
- If neither mapping is exact but the file is still in the diff, the comment
  thread appears in a box above that file's code, the way Graphite shows stale
  threads.
- If the file has no changes since your last review, the thread goes to a
  margin list at the bottom.

Replies are grouped with their root comment, so each box or inline row shows
the whole thread in order.

You can also write a new comment. Click a line on the right side, type, and
submit. The tool posts it to the PR as you.

## Security

The browser view runs a local HTTP server on `127.0.0.1`. Diff content and
comment bodies come from arbitrary PRs, so the tool treats them as untrusted:

- Every page value is HTML-escaped.
- A strict Content-Security-Policy blocks external resources.
- The server generates a random token at startup and requires it on every
  request. It also validates the `Host` header. Together these block CSRF and
  DNS-rebinding attacks against the comment-posting endpoint.
- The comment endpoint requires a JSON content type and accepts only a
  path and line that appear in the rendered diff.

## Notes and limitations

- The tool fetches and pins each PR head it uses under `refs/pr-since/`. This
  keeps a reviewed commit alive in your local repository even after a
  force-push. If a reviewed commit is already gone before the tool ever saw
  it, pass `--since` with a commit that still exists.
- Fork checkouts work without extra flags. The tool fetches from the remote
  that matches the base repository (for example `upstream`), where the PR's
  refs live.
- The project squashes PRs on merge to keep a linear history on `main`.

## Development

```
go build ./...
go vet ./...
go test ./...
```

CI runs `gofmt`, `go vet`, `go build`, and `go test -race` on every push and
pull request.
