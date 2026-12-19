//go:build !unix

package resolver

import "os"

func openConfinedNonBlocking(root *os.Root, rel string) (*os.File, error) {
	return root.Open(rel)
}
