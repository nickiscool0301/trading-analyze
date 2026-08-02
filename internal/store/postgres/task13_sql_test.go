package postgres

import (
	"strings"
	"testing"
)

func TestAdoptUnattachedReviewQueryHasBalancedPredicates(t *testing.T) {
	if !strings.Contains(adoptUnattachedReviewQuery, "details->>'reason'='verified object adopted without document linkage')") {
		t.Fatal("adoption review query is missing the closing predicate parenthesis")
	}
	depth := 0
	inString := false
	for i := 0; i < len(adoptUnattachedReviewQuery); i++ {
		switch adoptUnattachedReviewQuery[i] {
		case '\'':
			if inString && i+1 < len(adoptUnattachedReviewQuery) && adoptUnattachedReviewQuery[i+1] == '\'' {
				i++
				continue
			}
			inString = !inString
		case '(':
			if !inString {
				depth++
			}
		case ')':
			if !inString {
				depth--
			}
		}
		if depth < 0 {
			t.Fatal("adoption review query closes a predicate before opening it")
		}
	}
	if depth != 0 || inString {
		t.Fatalf("adoption review query is unbalanced: depth=%d inString=%v", depth, inString)
	}
}
