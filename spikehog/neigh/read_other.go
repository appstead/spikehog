//go:build !linux

package neigh

// Read gives no entries outside Linux: spikehog runs on Linux, and other systems only run its tests.
func Read() (Table, error) {
	return Table{}, nil
}
