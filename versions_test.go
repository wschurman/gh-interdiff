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

func TestMergeCandidates(t *testing.T) {
	// c seen first (t3) then undated (keep t3); a seen t1 then earlier t0
	// (keep t0); b undated. Result sorted by time, undated last.
	in := []candidate{{"c", "t3"}, {"a", "t1"}, {"b", ""}, {"a", "t0"}, {"c", ""}}
	got := mergeCandidates(in)
	want := []candidate{{"a", "t0"}, {"c", "t3"}, {"b", ""}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestLastReviewedHeadFrom(t *testing.T) {
	mk := func(login, state, commit, when string) review {
		r := review{CommitID: commit, State: state, SubmittedAt: when}
		r.User.Login = login
		return r
	}
	reviews := []review{
		mk("me", "CHANGES_REQUESTED", "c1", "2026-08-01T00:00:00Z"),
		mk("other", "COMMENTED", "c2", "2026-08-02T00:00:00Z"),
		mk("me", "COMMENTED", "c3", "2026-08-03T00:00:00Z"), // latest for me
		mk("me", "PENDING", "c4", "2026-08-09T00:00:00Z"),   // pending, ignored
	}
	if got := lastReviewedHeadFrom(reviews, "me"); got != "c3" {
		t.Errorf("lastReviewedHeadFrom(me) = %q, want c3", got)
	}
	if got := lastReviewedHeadFrom(reviews, "nobody"); got != "" {
		t.Errorf("lastReviewedHeadFrom(nobody) = %q, want empty", got)
	}
}

func TestVersionRef(t *testing.T) {
	for _, s := range []string{"v1", "V12", "v99"} {
		if !isVersionRef(s) {
			t.Errorf("%q should be a version ref", s)
		}
	}
	for _, s := range []string{"", "base", "abc1234", "3", "v", "v1a"} {
		if isVersionRef(s) {
			t.Errorf("%q should not be a version ref", s)
		}
	}

	vs := []version{{SHA: "sha1"}, {SHA: "sha2"}, {SHA: "sha3"}}
	if got, err := resolveVersionRef(vs, "v2"); err != nil || got != "sha2" {
		t.Errorf("v2 -> %q %v, want sha2", got, err)
	}
	if got, err := resolveVersionRef(vs, "V3"); err != nil || got != "sha3" {
		t.Errorf("V3 -> %q %v, want sha3", got, err)
	}
	if _, err := resolveVersionRef(vs, "v0"); err == nil {
		t.Error("v0 should be out of range")
	}
	if _, err := resolveVersionRef(vs, "v4"); err == nil {
		t.Error("v4 should be out of range")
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
