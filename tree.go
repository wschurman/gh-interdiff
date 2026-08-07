package main

import (
	"fmt"
	"strings"
)

// treeNode is a directory or file node in the sidebar file tree.
type treeNode struct {
	name     string // display segment; may be a compressed "a/b/c" path
	dir      bool
	children map[string]*treeNode
	order    []string // child keys in insertion order
	file     *fileDiff
	fileIdx  int
	comments int
}

// buildFileTree turns the flat file list into a tree, then compresses runs of
// single-child directories the way GitHub does (e.g. "src/util" as one node).
// counts[i] is the number of inline comments on files[i].
func buildFileTree(files []*fileDiff, counts []int) *treeNode {
	root := &treeNode{dir: true, children: map[string]*treeNode{}}
	for i, f := range files {
		parts := strings.Split(f.Path, "/")
		n := root
		for j, p := range parts {
			leaf := j == len(parts)-1
			child, ok := n.children[p]
			if !ok {
				child = &treeNode{name: p, dir: true, children: map[string]*treeNode{}}
				n.children[p] = child
				n.order = append(n.order, p)
			}
			n = child
			if leaf {
				n.dir = false
				n.file = f
				n.fileIdx = i
				if i < len(counts) {
					n.comments = counts[i]
				}
			}
		}
	}
	// Compress each top-level entry. The root itself is never rendered, so it
	// is not compressed.
	for _, k := range root.order {
		root.children[k] = compressNode(root.children[k])
	}
	return root
}

func compressNode(n *treeNode) *treeNode {
	for _, k := range n.order {
		n.children[k] = compressNode(n.children[k])
	}
	if n.dir && len(n.order) == 1 {
		only := n.children[n.order[0]]
		if only.dir {
			only.name = n.name + "/" + only.name
			return only
		}
	}
	return n
}

// renderTree writes the sidebar tree HTML. depth drives indentation.
func renderTree(b *strings.Builder, n *treeNode, depth int) {
	for _, k := range n.order {
		c := n.children[k]
		pad := depth * 14
		if c.dir {
			fmt.Fprintf(b, "<details class=td open><summary style=\"padding-left:%dpx\">"+
				"%s<span class=tn>%s</span></summary>",
				pad, folderSVG, esc(c.name))
			renderTree(b, c, depth+1)
			b.WriteString("</details>")
			continue
		}
		badge := ""
		if c.comments > 0 {
			badge = fmt.Sprintf("<span class=cbadge>%s%d</span>", commentSVG, c.comments)
		}
		// Indent files one full level past their folder row (matching the
		// per-depth step) so they read as nested under it.
		fmt.Fprintf(b, "<a class=tf href=\"#f%d\" data-path=\"%s\" "+
			"style=\"padding-left:%dpx\">%s<span class=tn>%s</span>%s</a>",
			c.fileIdx, esc(strings.ToLower(pathOf(c.file))), pad+14,
			statusIcon(c.file.Status), esc(c.name), badge)
	}
}

func pathOf(f *fileDiff) string {
	if f == nil {
		return ""
	}
	return f.Path
}

// fileCommentCounts returns, per file index, how many live comments are
// anchored to that file, mirroring how renderPage places them.
func fileCommentCounts(files []*fileDiff, live []*comment) []int {
	byNew := map[string]int{}
	byLeft := map[string]int{}
	for i, f := range files {
		byNew[f.Path] = i
		left := f.OldPath
		if left == "" {
			left = f.Path
		}
		byLeft[left] = i
	}
	counts := make([]int, len(files))
	for _, c := range live {
		if c.placeSide == "old" {
			if i, ok := byLeft[c.placePath]; ok {
				counts[i]++
			}
		} else if i, ok := byNew[c.placePath]; ok {
			counts[i]++
		}
	}
	return counts
}
