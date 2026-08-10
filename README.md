# gh-interdiff

A [GitHub CLI](https://cli.github.com/) extension. It opens a browser-based
review interface for a pull request that lets you diff any two of its
versions without base-branch churn.

## The problem

You review a PR at some point in time. The author then makes changes and asks
for a re-review. You want to see only the new changes. A plain diff does not
give you this. The author may rebase, amend, squash, or add merge commits.
Each of these rewrites the commit graph. A naive "compare two commits" view
then shows base-branch churn that the author never wrote.

For background, see [this write-up on incremental review][gist].

[gist]: https://gist.github.com/thoughtpolice/9c45287550a56b2047c6311fbadebed2

## How it works

The tool compares two trees that sit on the same base, so base churn cancels
out:

```
base_T      = merge-base(head_T, target)
base_now    = merge-base(head_now, target)
synthetic_T = merge-tree(--merge-base=base_T, base_now, head_T)
review_diff = diff(synthetic_T, head_now)
```

`head_T` is the base version — the PR head when you reviewed it, or any
version you select. `head_now` is the target version, by default the current
PR head. `synthetic_T` replays the PR content as of `head_T` onto the current
base as one 3-way merge. The final diff then shows only the author's new work.

This method looks at trees, not commits. Merge commits, rebases, amends, and
squashes all rewrite the commit graph, but none of them change the tree. So
the tool is workflow-agnostic.

## Install

```
gh extension install wschurman/gh-interdiff
```

Requirements: `git` 2.38 or newer, and an authenticated `gh`.

Run it from inside a local clone of the repository — the diff is computed
with your local git. A fork checkout works; the tool finds the remote that
matches the PR's repository.

## Usage

```
gh interdiff                     # review the current branch's PR in a browser
gh interdiff 123                 # review a specific PR
gh interdiff --base v2 --target v5  # diff two specific versions
gh interdiff --non-interactive   # print the diff to stdout
```

The PR number is optional; without it, the tool infers the PR from the current
branch. The diff starts at your last submitted review when you have one, and
covers the whole PR otherwise. A picker in the browser view switches the base
and target to any two versions.

See [FEATURES.md](FEATURES.md) for the full feature list, all flags, and the
security model.

## Development

```
go build ./...
go vet ./...
go test ./...
```

CI runs `gofmt`, `go vet`, `go build`, and `go test -race` on every push and
pull request.
