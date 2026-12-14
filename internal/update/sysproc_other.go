//go:build !unix

package update

import "os/exec"

// detach is a no-op off Unix: the update scripts only run on the speaker.
func detach(cmd *exec.Cmd) {}
