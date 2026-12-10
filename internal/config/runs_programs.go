package config

// RunsPrograms reports whether a check type starts a program on the probe
// node. Only administrators may add or change such a monitor.
func RunsPrograms(t string) bool {
	switch t {
	case "EXEC", "SERVICE", "TAILSCALE":
		return true
	}
	return false
}
