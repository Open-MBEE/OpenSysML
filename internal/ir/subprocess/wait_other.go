//go:build unix && !linux && !darwin && !dragonfly && !freebsd && !netbsd && !openbsd

package subprocess

func waitWithoutReaping(int) bool { return false }
