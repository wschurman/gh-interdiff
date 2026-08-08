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

```
gh pr-since                     # review the current branch's PR (whole PR) in a browser
gh pr-since 123                 # review a specific PR
gh pr-since --since-last-review # only what changed since your last review
gh pr-since --non-interactive   # print the diff to stdout
```

The PR number is optional; without it, the tool infers the PR from the current
branch. By default the browser view opens on the whole PR, with a picker to
switch the base and target to any two versions; `--since-last-review` opens it on
just the changes since your last review.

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
