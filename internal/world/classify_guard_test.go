package world

// The action set is closed: every write either answers an event or changes the
// branch so it can be answered (PRD §8, §12). Nothing in it asks a person for
// attention, and the tests below are the proof rather than the promise.
//
// The guard reads classify.go itself, so adding "ping" to a writer fails here
// with the file and line even when the classifier's own table tests still pass.
// In this package the vocabulary is data: a string literal is the moment the
// set grows, and growing it is a deliberate edit that review can see.
//
// The tree today carries Kind as a bare string. Issue #79 gives it a closed
// type, Kinds and Validate; every assertion below reads a kind through string(),
// so it keeps compiling when that lands and the closed set is asserted in two
// places: the constants and the producer.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// responseKinds is the closed set of writes an action may stand for: fix the
// branch, or answer the event and change nothing else. Adding a member is a
// deliberate edit to this list, which is the point.
var responseKinds = []string{"fix", "reply"}

// attentionPhrases are the multi-word requests PRD §8 and §12 keep out of the
// vocabulary. A literal is lowercased, split on anything that is not a letter
// or digit, split again at camelCase, and adjacent words joined with "_", so
// requestReview, request_review and "request review" all match.
var attentionPhrases = []string{
	"any_update",
	"ask_for_review",
	"request_merge",
	"request_review",
}

// attentionWords are the single verbs a request for attention is built from.
// They are compared as whole words, never as substrings: closed is an input
// this package reads, close is a write it must never make; approved is a review
// state, approve is a verdict it must never give.
var attentionWords = []string{
	"approve",
	"ask",
	"assign",
	"bump",
	"close",
	"mention",
	"merge",
	"notify",
	"nudge",
	"ping",
	"reopen",
	"replace",
	"request",
}

// TestActionsEmitOnlyClosedKinds drives every trigger form the classifier
// documents through Actions and asserts the producer cannot return a verb the
// closed set does not hold. The source scan below proves the file has no
// attention literal; this proves the running code emits none either, even when
// the value is assembled rather than written down.
func TestActionsEmitOnlyClosedKinds(t *testing.T) {
	tests := []struct {
		name  string
		world func() World
		want  []string // every kind this World must produce
	}{
		{
			name: "a changes-requested review is a fix",
			world: func() World {
				w := openPR()
				w.Reviews = []Review{{ID: 1002, State: "CHANGES_REQUESTED", Author: "bfs2021"}}
				return w
			},
			want: []string{"fix"},
		},
		{
			name: "a new comment is a reply",
			world: func() World {
				w := openPR()
				w.Comments = []Comment{{ID: 2002, Author: "bfs2021"}}
				return w
			},
			want: []string{"reply"},
		},
		{
			name: "a red check is a fix",
			world: func() World {
				w := openPR()
				w.Checks = []Check{{ID: 5, Name: "build", Status: "completed", Conclusion: "failure"}}
				return w
			},
			want: []string{"fix"},
		},
		{
			name: "every trigger form at once",
			world: func() World {
				w := openPR()
				w.Reviews = []Review{{ID: 1002, State: "CHANGES_REQUESTED", Author: "bfs2021"}}
				w.Comments = []Comment{{ID: 2002, Author: "bfs2021"}}
				w.Checks = []Check{{ID: 5, Name: "build", Status: "completed", Conclusion: "failure"}}
				return w
			},
			want: []string{"fix", "reply"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.world().Actions(ourLogin)
			seen := make([]string, 0, len(got))
			for _, a := range got {
				kind := string(a.Kind)
				if !slices.Contains(responseKinds, kind) {
					t.Errorf("action %q has kind %q, which is outside the closed set %v", a.TriggerID, kind, responseKinds)
				}
				if verb, bad := attentionIn(kind); bad {
					t.Errorf("action %q has kind %q, a request-for-attention verb (%q); the action set is response only (PRD §8, §12)",
						a.TriggerID, kind, verb)
				}
				if !slices.Contains(seen, kind) {
					seen = append(seen, kind)
				}
			}
			sort.Strings(seen)
			want := append([]string(nil), tt.want...)
			sort.Strings(want)
			if !slices.Equal(seen, want) {
				t.Errorf("kinds produced = %v, want %v", seen, want)
			}
		})
	}
}

// TestKindConstantsAreTheClosedSet pins the vocabulary at the declaration as
// well as at the producer: a third kind constant in classify.go fails here even
// if no writer uses it yet, so the deny list cannot be bypassed by adding a
// member nobody remembered to ban. Constants are found by the package's own
// convention, a name beginning with "kind"; the producer test above catches a
// member that skips the convention and is still returned.
func TestKindConstantsAreTheClosedSet(t *testing.T) {
	fset := token.NewFileSet()
	path := classifyPath(t)
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}

	var got []string
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if !strings.HasPrefix(strings.ToLower(name.Name), "kind") || i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				value, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatalf("%s: unquote %s: %v", fset.Position(lit.Pos()), lit.Value, err)
				}
				got = append(got, value)
			}
		}
	}

	want := append([]string(nil), responseKinds...)
	sort.Strings(got)
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Fatalf("kind constants in classify.go = %v, want %v; a new kind is a deliberate edit to the closed set",
			got, want)
	}
	for _, kind := range got {
		if verb, bad := attentionIn(kind); bad {
			t.Errorf("kind constant %q is a request-for-attention verb (%q); the action set is response only (PRD §8, §12)",
				kind, verb)
		}
	}
}

// TestClassifySourceHasNoAttentionVerb is the absence proof: it parses
// classify.go and refuses any string literal that is a request for attention.
// Only literals are inspected. A doc comment quoting the PRD is not a
// BasicLit; a literal a writer actually uses is.
func TestClassifySourceHasNoAttentionVerb(t *testing.T) {
	fset := token.NewFileSet()
	path := classifyPath(t)
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}

	inspected := 0
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		inspected++
		value, err := strconv.Unquote(lit.Value)
		if err != nil {
			t.Fatalf("%s: unquote %s: %v", fset.Position(lit.Pos()), lit.Value, err)
		}
		if verb, bad := attentionIn(value); bad {
			t.Errorf("%s: string literal %q is a request-for-attention verb (%q); the action set is response only (PRD §8, §12)",
				fset.Position(lit.Pos()), value, verb)
		}
		return true
	})
	if inspected == 0 {
		t.Fatal("classify.go: no string literals inspected; the guard passed without reading the source")
	}
}

// TestDenyListCatchesRequestsForAttention is the control for the two scans
// above. If the matcher rots, they would pass over a request for attention
// without saying anything. The allowed list is the other half: an input the
// classifier reads (closed, approved, CHANGES_REQUESTED) or a word that merely
// begins like a banned one (reopened) must not trip the matcher.
func TestDenyListCatchesRequestsForAttention(t *testing.T) {
	for _, s := range []string{
		"request_review", "request-review", "requestReview", "request review",
		"request_merge", "requestMerge", "ask_for_review", "any_update",
		"bump", "ping", "mention", "close", "reopen", "replace", "merge",
		"approve", "assign", "notify", "nudge", "ask",
	} {
		if _, bad := attentionIn(s); !bad {
			t.Errorf("attentionIn(%q) = false, want true; the deny list would pass a request for attention", s)
		}
	}
	for _, s := range []string{
		"reply", "fix", "closed", "approved", "CHANGES_REQUESTED",
		"reopened", "replacement", "review:", "comment:", "check:build:failure",
	} {
		if verb, bad := attentionIn(s); bad {
			t.Errorf("attentionIn(%q) = %q, want false; a response or an input is not a request for attention", s, verb)
		}
	}
}

// attentionIn reports the deny-list entry s carries, if any. Words are compared
// whole; adjacent pairs are compared with "_" between them, so any spelling of
// a two-word request lands on the same entry.
func attentionIn(s string) (string, bool) {
	ws := words(s)
	for i, w := range ws {
		for _, banned := range attentionWords {
			if w == banned {
				return banned, true
			}
		}
		if i+1 == len(ws) {
			continue
		}
		pair := w + "_" + ws[i+1]
		for _, banned := range attentionPhrases {
			if pair == banned {
				return banned, true
			}
		}
	}
	return "", false
}

// words splits a string literal into the lowercase words a deny-list entry is
// compared against. Anything that is not a letter or digit separates words, and
// so does a lower-to-upper step, so "requestReview" is request, review.
func words(s string) []string {
	var (
		out      []string
		cur      []rune
		lowerRun bool
	)
	flush := func() {
		if len(cur) == 0 {
			return
		}
		out = append(out, strings.ToLower(string(cur)))
		cur = cur[:0]
		lowerRun = false
	}
	for _, r := range s {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
		case unicode.IsUpper(r):
			if lowerRun {
				flush()
			}
			cur = append(cur, r)
		default:
			cur = append(cur, r)
			lowerRun = unicode.IsLower(r)
		}
	}
	flush()
	return out
}

// classifyPath names the one file the action set is written in. If it ever
// moves, this list moves with it; that edit is visible in review, which is the
// point of pinning absence to a file.
func classifyPath(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller: no caller")
	}
	return filepath.Join(filepath.Dir(file), "classify.go")
}
