//go:build !linux && !darwin

package neigh

// Read gives no entries outside Linux and macOS, which spikehog does not run on; they only run its tests.
func Read() (Table, error) {
	return Table{}, nil
}
