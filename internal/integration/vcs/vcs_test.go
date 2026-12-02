package vcs

import (
	"errors"
	"testing"
)

func TestSplitRepoFullName(t *testing.T) {
	tests := []struct {
		input     string
		wantOwner string
		wantRepo  string
		wantErr   bool
	}{
		{input: "zeshhq/zesh", wantOwner: "zeshhq", wantRepo: "zesh"},
		{input: "zeshhq/zesh.git", wantOwner: "zeshhq", wantRepo: "zesh"},
		{input: "  zeshhq/zesh  ", wantOwner: "zeshhq", wantRepo: "zesh"},
		{input: "", wantErr: true},
		{input: "zeshhq", wantErr: true},
		{input: "/zesh", wantErr: true},
		{input: "zeshhq/", wantErr: true},
		{input: "a/b/c", wantErr: true},
	}

	for _, tc := range tests {
		owner, repo, err := SplitRepoFullName(tc.input)
		if tc.wantErr {
			if !errors.Is(err, ErrInvalidRepo) {
				t.Fatalf("SplitRepoFullName(%q): expected ErrInvalidRepo, got %v", tc.input, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("SplitRepoFullName(%q) unexpected error: %v", tc.input, err)
		}
		if owner != tc.wantOwner || repo != tc.wantRepo {
			t.Fatalf("SplitRepoFullName(%q) = (%q, %q), want (%q, %q)", tc.input, owner, repo, tc.wantOwner, tc.wantRepo)
		}
	}
}
