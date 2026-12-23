package message

import "testing"

func TestCanTransition(t *testing.T) {
	statuses := []Status{StatusQueued, StatusPublished, StatusProcessing, StatusRetrying, StatusSent, StatusFailed}
	want := map[[2]Status]bool{
		{StatusQueued, StatusPublished}:     true,
		{StatusQueued, StatusProcessing}:    true,
		{StatusPublished, StatusProcessing}: true,
		{StatusProcessing, StatusRetrying}:  true,
		{StatusProcessing, StatusSent}:      true,
		{StatusProcessing, StatusFailed}:    true,
		{StatusRetrying, StatusProcessing}:  true,
		{StatusRetrying, StatusFailed}:      true,
	}
	for _, from := range statuses {
		for _, to := range statuses {
			if got := CanTransition(from, to); got != want[[2]Status{from, to}] {
				t.Errorf("CanTransition(%q, %q) = %t", from, to, got)
			}
		}
	}
}

func TestTerminal(t *testing.T) {
	for _, status := range []Status{StatusQueued, StatusPublished, StatusProcessing, StatusRetrying} {
		if status.Terminal() {
			t.Errorf("%q is terminal", status)
		}
	}
	for _, status := range []Status{StatusSent, StatusFailed} {
		if !status.Terminal() {
			t.Errorf("%q is not terminal", status)
		}
	}
}
