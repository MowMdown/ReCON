//go:build !linux

package steam

// lowerThreadPriority does nothing off Linux (ReCON runs in a Linux
// container; this lets it build on a Mac or Windows for development).
func lowerThreadPriority() {}
