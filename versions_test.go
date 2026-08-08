package main

import (
	"reflect"
	"testing"
)

func commitNode(oid, when string) tlNode {
	n := tlNode{Typename: "PullRequestCommit"}
	n.Commit.OID = oid
	n.Commit.CommittedDate = when
	return n
}

func forceNode(after, when string) tlNode {
	n := tlNode{Typename: "HeadRefForcePushedEvent", CreatedAt: when}
	n.AfterCommit.OID = after
	return n
}

func TestReconstructHeads(t *testing.T) {
	// Two commits pushed together (one version = the tip c2), then a
	// force-push to f1, then another commit c3. Head is c3.
	nodes := []tlNode{
		commitNode("c1", "t1"),
		commitNode("c2", "t2"),
		forceNode("f1", "t3"),
		commitNode("c3", "t4"),
	}
	got := reconstructHeads(nodes, "c3")
	want := []candidate{{"c2", "t2"}, {"f1", "t3"}, {"c3", "t4"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestReconstructHeadsAppendsCurrentHead(t *testing.T) {
	// The current head is not otherwise in the timeline; it must be appended.
	nodes := []tlNode{forceNode("f1", "t1")}
	got := reconstructHeads(nodes, "head9")
	want := []candidate{{"f1", "t1"}, {"head9", ""}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestReconstructHeadsDedupes(t *testing.T) {
	// If the current head equals the last timeline head, it is not repeated.
	nodes := []tlNode{commitNode("c1", "t1"), forceNode("f1", "t2")}
	got := reconstructHeads(nodes, "f1")
	want := []candidate{{"c1", "t1"}, {"f1", "t2"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSplitRepo(t *testing.T) {
	cases := []struct {
		in          string
		owner, name string
		ok          bool
	}{
		{"acme/widgets", "acme", "widgets", true},
		{"a/b/c", "a", "b/c", true},
		{"noslash", "", "", false},
		{"/x", "", "", false},
		{"x/", "", "", false},
	}
	for _, c := range cases {
		o, n, ok := splitRepo(c.in)
		if o != c.owner || n != c.name || ok != c.ok {
			t.Errorf("splitRepo(%q) = (%q,%q,%v), want (%q,%q,%v)",
				c.in, o, n, ok, c.owner, c.name, c.ok)
		}
	}
}

func TestFormatWhen(t *testing.T) {
	if formatWhen("") != "" || formatWhen("bad") != "" {
		t.Error("empty/invalid should format to empty")
	}
	if got := formatWhen("2026-08-04T05:10:00Z"); got == "" {
		t.Error("a valid RFC3339 timestamp should format non-empty")
	}
}
