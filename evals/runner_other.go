//go:build !unix

package main

import (
	"os"
	"os/exec"
)

func configureProcessGroup(_ *exec.Cmd) {}

func shutdownSignals() []os.Signal {
	return []os.Signal{os.Interrupt}
}
