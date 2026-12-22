package kds

import (
	"strings"
	"testing"
)

func TestValidTransition(t *testing.T) {
	tests := []struct {
		current string
		next    string
		valid   bool
	}{
		{StatusQueued, StatusPreparing, true},
		{StatusPreparing, StatusReady, true},
		{StatusQueued, StatusReady, false},
		{StatusReady, StatusPreparing, false},
		{StatusCancelled, StatusPreparing, false},
	}
	for _, tt := range tests {
		t.Run(tt.current+"_to_"+tt.next, func(t *testing.T) {
			if got := validTransition(tt.current, tt.next); got != tt.valid {
				t.Errorf("validTransition(%q, %q) = %t, want %t", tt.current, tt.next, got, tt.valid)
			}
		})
	}
}

func TestLimitNotesCapsUnicodeText(t *testing.T) {
	notes := strings.Repeat(" kopi ☕", maxKDSNotesRunes)
	got := limitNotes(notes)
	if count := len([]rune(got)); count != maxKDSNotesRunes {
		t.Fatalf("limitNotes rune count = %d, want %d", count, maxKDSNotesRunes)
	}
	if got := limitNotes("short note"); got != "short note" {
		t.Fatalf("limitNotes changed short text: %q", got)
	}
}
