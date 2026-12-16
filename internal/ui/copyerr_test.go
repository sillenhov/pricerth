package ui

import (
	"errors"
	"fmt"
	"os/exec"
	"reflect"
	"testing"

	"pricerth/internal/clipboard"
)

// The overlay says when the copy itself failed, by the clipboard package's error types (main.go
// wraps them).
func TestCopyErrorStates(t *testing.T) {
	wrap := func(err error) error { return fmt.Errorf("failed to read the item from the clipboard: %w", err) }
	copyErr := wrap(&clipboard.CopyError{Err: errors.New("exit status 1")})
	readErr := wrap(&clipboard.ReadError{Err: &exec.Error{Name: "wl-paste", Err: exec.ErrNotFound}})
	tests := []struct {
		name    string
		err     error
		want    answerView
		details bool // Details offered, with the cause
	}{
		{"ydotool failed", copyErr, answerView{Kind: answerMessage, Title: "Could not copy the item",
			Sentence: textCopyFailedDo, Hint: textCopyFailedFix}, true},
		{"wl-paste missing", readErr, answerView{Kind: answerMessage, Title: "Could not read the clipboard",
			Sentence: textCauseInDetails}, true},
		{"empty clipboard", wrap(clipboard.ErrNoText), answerView{Kind: answerMessage, Title: "No item copied",
			Sentence: textNoItemDo, Hint: textNoItemHint}, false},
		// Not by its text: an untyped error that mentions the clipboard is
		// any other failure.
		{"untyped", errors.New("the clipboard said no"), answerView{Kind: answerMessage, Title: textCheckFailed,
			Sentence: textFailedOther}, true},
	}
	for _, tt := range tests {
		vm := errorViewModel(tt.err, "")
		if a := vm.answer(); !reflect.DeepEqual(a, tt.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", tt.name, a, tt.want)
		}
		if b := vm.band(); b.Title != "pricerth" || !b.Plain {
			t.Errorf("%s: band %+v", tt.name, b)
		}
		acts := vm.actions()
		if (len(acts) == 1 && acts[0].Cmd == keyDetails) != tt.details {
			t.Errorf("%s: actions %+v", tt.name, acts)
		}
		if !tt.details {
			continue
		}
		cause := ""
		for _, s := range vm.details() {
			if s.Heading == headingCause && len(s.Lines) > 0 {
				cause = s.Lines[0].Cells[0]
			}
		}
		if want := sentence(tt.err.Error()); cause != want {
			t.Errorf("%s: cause %q, want %q", tt.name, cause, want)
		}
	}
}
