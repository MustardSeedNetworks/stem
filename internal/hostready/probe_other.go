//go:build !linux

package hostready

// Check reports nothing: the readings are Linux's, and other builds have no
// reflector dataplane to slow down.
func Check(_ []string) Report {
	return Evaluate(Host{})
}
