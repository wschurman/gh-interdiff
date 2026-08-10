# Features

Reference for `gh-interdiff`. For the high-level overview and the algorithm,
see [README.md](README.md).

## Commands and flags

```
gh interdiff [<pr>] [flags]
```

When `<pr>` is omitted, the tool infers it from the current branch.

| Flag | Description |
| --- | --- |
| `--non-interactive` | Print the diff to stdout instead of serving a page. |
| `--list-versions` | List the PR's version history (heads over time) and exit. |
| `--repo owner/name` | Target repository. Requires an explicit `<pr>`. |
| `--remote name` | Git remote to fetch from. Default: the remote that matches the repository. |
| `--base SHA\|vN\|base` | Base version to diff from: a head SHA, a `vN` label, or `base` for the PR base (the whole PR). |
| `--since-last-review` | Error instead of falling back to the whole PR when you have no submitted review. |
| `--target SHA\|vN` | Target version to diff to: a head SHA or a `vN` label. Default: the current PR head. |
| `--reviewer LOGIN` | Whose reviews anchor the diff. Default: `@me`. |
| `--exclude GLOB` | Extra path glob to exclude. Repeatable. |
| `--port N` | Port for the browser view. Default: a random free port. |
| `--no-open` | Do not open a browser. |
| `--debug` | Log diagnostics (git commands with timings, API calls, resolved heads) to stderr. Safe with `--non-interactive`, since the diff stays on stdout. |

The default base adapts: the diff starts at your most recent submitted review
when you have one, and covers the whole PR (the target branch base to the
current head) otherwise. The terminal prints which base was chosen, and the
picker button and "Your last review" pill show it in the browser. Pass
`--base base` to force the whole PR, or `--base <sha>` to start from a
specific past PR head.

Note: GitHub counts a comment-only review as a review. If a drive-by comment
anchored the default somewhere surprising, the picker shows exactly which
version carries the "Your last review" pill; pick "Base" to see the whole PR.

## Choosing versions to diff

A PR's head moves every time the author pushes — a new commit, a rebase, an
amend, or a force-push. Each of those heads is a "version". List them with:

```
gh interdiff 123 --list-versions
```

The list is reconstructed from the GitHub timeline (oldest first), marking your
last-reviewed version and the latest. Diff any two versions by passing their
`vN` labels (or their SHAs):

```
gh interdiff 123 --base v1 --target v3
```

The diff between the two cancels base-branch churn the same way the default
whole-PR view does, so a rebase between the two versions does not show up as
changes.

In the browser view, the header has a picker button labelled with the current
selection (for example `v1 → v3`). It opens the same version list in two
columns — base (left) and target (right). Choose a base and a target and the
page reloads showing that diff. The server recomputes and caches each
selection, so revisiting one is instant.

A **Base** row at the top of the list selects the target branch base as the
left side, giving the full PR diff (base branch → target) rather than an
incremental one; on the command line it is `--base base`. Selecting your
last-reviewed version as the base gives the incremental "since I reviewed"
view. The default picks between these automatically: your last review when
one exists, the Base row otherwise.

Versions the tool has fetched are pinned under `refs/interdiff/` and stay
available. A version force-pushed away before the tool ever saw it may be
listed as `[unavailable]`; GitHub may have garbage-collected the commit.

The tool excludes common generated and lock files by default (for example
`package-lock.json`, `*.lock`, `go.sum`, `*.pb.go`). Use `--exclude` to add
more.

## Browser view

The browser view shows the incremental diff with syntax highlighting. It
picks a language from each file name and colors the code with GitHub's light
and dark palettes, following your system theme. Highlighting runs on the
server, so the page still loads no external resources. The PR title, the
`repo#number` reference, and every commit hash link to GitHub.

The page opens immediately onto a loading view and fills in once the diff is
computed. When you close the tab, the server exits on its own a few seconds
later. Pass `--no-open` to keep the server running for manual or scripted use
instead.

## File tree sidebar

A sidebar lists the changed files as a collapsible tree, like GitHub. It
compresses single-child directory chains into one node, marks each file with
an add/modify/delete/rename icon, and shows a comment count per file. A filter
box at the top narrows the tree as you type. Drag the divider between the
sidebar and the diff to resize it; the width is remembered.

## Review comments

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

- The tool fetches and pins each PR head it uses under `refs/interdiff/`. This
  keeps a reviewed commit alive in your local repository even after a
  force-push. If a reviewed commit is already gone before the tool ever saw
  it, pass `--base` with a commit that still exists.
- Fork checkouts work without extra flags. The tool fetches from the remote
  that matches the base repository (for example `upstream`), where the PR's
  refs live.
