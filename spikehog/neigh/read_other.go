//go:build !linux && !darwin

package neigh

// Read gives no entries outside Linux and macOS, which spikehog does not run on; they only run its tests.
func Read() (Table, error) {
	return Table{}, nil
}

// ReadLive is Read here: only spikehog-dhcp tells live entries apart, and it runs on Linux.
func ReadLive() (all, live Table, err error) {
	all, err = Read()

	return all, Table{}, err
}
