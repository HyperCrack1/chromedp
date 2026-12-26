//go:build windows

package chromedp

import "testing"

func TestBrowserTreeMembers(t *testing.T) {
	entries := []browserTreeEntry{
		{PID: 100, Parent: 1, Created: 1000},
		{PID: 101, Parent: 100, Created: 1001},
		{PID: 102, Parent: 101, Created: 1002},
		{PID: 200, Parent: 1, Created: 2000},
		{PID: 201, Parent: 200, Created: 2001},
		{PID: 103, Parent: 100, Created: 900},
	}

	roots := map[uint32]uint64{100: 1000}

	selected := browserTreeMembers(entries, roots)

	for _, pid := range []uint32{100, 101, 102} {
		if _, ok := selected[pid]; !ok {
			t.Fatalf("expected PID %d missing", pid)
		}
	}

	for _, pid := range []uint32{200, 201, 103} {
		if _, ok := selected[pid]; ok {
			t.Fatalf("unexpected PID %d selected", pid)
		}
	}

	t.Log("Root selection: PASS")
	t.Log("Child selection: PASS")
	t.Log("Grandchild selection: PASS")
	t.Log("Unrelated process exclusion: PASS")
	t.Log("Stale parent PID exclusion: PASS")
}

func TestBrowserTreeReusedRoot(t *testing.T) {
	entries := []browserTreeEntry{
		{PID: 100, Parent: 1, Created: 5000},
		{PID: 101, Parent: 100, Created: 5001},
	}

	roots := map[uint32]uint64{100: 1000}

	if got := browserTreeMembers(entries, roots); len(got) != 0 {
		t.Fatal("reused root PID must not be selected")
	}

	t.Log("Reused root PID exclusion: PASS")
}
