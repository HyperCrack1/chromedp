//go:build windows

package chromedp

type browserTreeEntry struct {
	PID     uint32
	Parent  uint32
	Created uint64
}

// browserTreeMembers selects descendants of verified roots.
// Creation times prevent following stale parent PID references.
func browserTreeMembers(
	entries []browserTreeEntry,
	roots map[uint32]uint64,
) map[uint32]uint64 {
	selected := make(map[uint32]uint64)

	for _, entry := range entries {
		if created, ok := roots[entry.PID]; ok &&
			created != 0 && created == entry.Created {
			selected[entry.PID] = created
		}
	}

	for {
		changed := false

		for _, entry := range entries {
			if entry.PID == 0 || entry.Created == 0 {
				continue
			}

			if _, exists := selected[entry.PID]; exists {
				continue
			}

			parentCreated, ok := selected[entry.Parent]

			if !ok || entry.Created < parentCreated {
				continue
			}

			selected[entry.PID] = entry.Created
			changed = true
		}

		if !changed {
			return selected
		}
	}
}
