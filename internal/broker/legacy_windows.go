//go:build windows

package broker

func ownerUID(string) (uint32, bool) { return 0, false }
