//go:build windows

package main

import (
	"errors"
	"testing"
)

func TestWindowsCloseConfirmation(t *testing.T) {
	for _, tc := range []struct {
		answer  string
		err     error
		prevent bool
	}{
		{"Yes", nil, false},
		{"No", nil, true},
		{"Cancel", nil, true},
		{"", nil, true},
		{"Error", nil, true},
		{"Yes", errors.New("dialog failed"), true},
	} {
		t.Run(tc.answer, func(t *testing.T) {
			if got := preventClose(tc.answer, tc.err); got != tc.prevent {
				t.Fatalf("answer %q: prevent=%v, want %v", tc.answer, got, tc.prevent)
			}
		})
	}
}
