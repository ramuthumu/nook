package main

import (
	"os"
	"os/exec"
)

func containerExecutable() string {
	if path, err := exec.LookPath("container"); err == nil {
		return path
	}
	for _, path := range []string{"/opt/homebrew/bin/container", "/usr/local/bin/container"} {
		if st, err := os.Stat(path); err == nil && !st.IsDir() && st.Mode()&0111 != 0 {
			return path
		}
	}
	return "container"
}
