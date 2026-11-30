package broker

import "path/filepath"

// TrustPolicy decides whether a path (a tool the broker will execute, or an
// administrator-owned registry or catalog file) can be influenced by a
// developer account. A path is trusted only if the file, every directory above
// it, and every symlink on the way are owned by a trusted account and are not
// writable by group or others (REQ-MONO-076d).
//
// The check is structural: it asks who can change the thing, not whether the
// thing looks right, because a developer who can write a directory can
// substitute whatever the broker is about to run.
type TrustPolicy struct {
	// TrustedUIDs are the accounts that may own trusted paths. Empty means root
	// only. Tests name the current user to stand in for root.
	TrustedUIDs []uint32
	// StopAt bounds the ancestor walk: nodes above it are not checked. Empty
	// means walk to the filesystem root. It exists so tests behave the same
	// wherever the temporary directory lives; production leaves it empty.
	StopAt string
}

func (p TrustPolicy) trustedUID(uid uint32) bool {
	if len(p.TrustedUIDs) == 0 {
		return uid == 0
	}
	for _, u := range p.TrustedUIDs {
		if u == uid {
			return true
		}
	}
	return false
}

// underStop reports whether node is StopAt or below it (or StopAt is unset).
func underStop(stop, node string) bool {
	if stop == "" || node == stop {
		return true
	}
	return len(node) > len(stop) && node[:len(stop)] == stop && node[len(stop)] == filepath.Separator
}
