package main

import (
	"errors"
	"testing"
)

func TestResolveBase(t *testing.T) {
	sha := "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"
	rev := "abcabcabcabcabcabcabcabcabcabcabcabcabca"
	noReview := func() (string, error) { return "", nil }
	hasReview := func() (string, error) { return rev, nil }
	reviewErr := func() (string, error) { return "", errors.New("no submitted review") }

	// Explicit "base" sentinel: whole PR, review not consulted.
	headT, full, fromRev, err := resolveBase(fullBaseRef, hasReview)
	if err != nil || !full || fromRev || headT != "" {
		t.Errorf("sentinel: got (%q,%v,%v,%v)", headT, full, fromRev, err)
	}

	// Explicit SHA wins over any review.
	headT, full, fromRev, err = resolveBase(sha, hasReview)
	if err != nil || full || fromRev || headT != sha {
		t.Errorf("explicit sha: got (%q,%v,%v,%v)", headT, full, fromRev, err)
	}

	// Invalid explicit base rejected.
	if _, _, _, err := resolveBase("--not-a-sha", hasReview); err == nil {
		t.Error("invalid base should error")
	}

	// Adaptive default: last review anchors when one exists.
	headT, full, fromRev, err = resolveBase("", hasReview)
	if err != nil || full || !fromRev || headT != rev {
		t.Errorf("adaptive with review: got (%q,%v,%v,%v)", headT, full, fromRev, err)
	}

	// Adaptive default: whole PR when there is no review.
	headT, full, fromRev, err = resolveBase("", noReview)
	if err != nil || !full || fromRev || headT != "" {
		t.Errorf("adaptive without review: got (%q,%v,%v,%v)", headT, full, fromRev, err)
	}

	// The lookup's error (e.g. --since-last-review with no review) propagates.
	if _, _, _, err := resolveBase("", reviewErr); err == nil {
		t.Error("lookup error should propagate")
	}
}
