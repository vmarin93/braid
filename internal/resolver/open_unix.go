//go:build unix

package resolver

import (
	"os"
	"syscall"
)

// openConfinedNonBlocking opens a file inside root with O_NONBLOCK so a TOCTOU swap to a
// FIFO/named pipe cannot hang ReadSlice waiting for a writer. O_NONBLOCK is a no-op on regular files.
func openConfinedNonBlocking(root *os.Root, rel string) (*os.File, error) {
	return root.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
