package main

import (
	"strings"
	"testing"
)

func TestServiceOrder(t *testing.T) {
	for _, tc := range []struct{ responses, want string }{
		{"old old new old new new", "available"},
		{"old unreachable new old unreachable new", "mixed-gap"},
		{"old unreachable unreachable old new unreachable", "lost"},
		{"old unreachable new old new new", "asymmetric"},
		{"unreachable old new old new new", "inconclusive"},
		{"old old new old new unreachable", "inconclusive"},
		{"old old", "inconclusive"},
	} {
		var samples []sample
		for _, v := range strings.Fields(tc.responses) {
			samples = append(samples, sample{Response: v})
		}
		if got := classify(samples); got != tc.want {
			t.Errorf("%s got %s, want %s", tc.responses, got, tc.want)
		}
	}
}
