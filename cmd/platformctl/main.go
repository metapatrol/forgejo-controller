package main

import (
	"fmt"
	"os"
)

var (
	version = "dev"
	commit  = "unknown"
	builtAt = "unknown"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "version" || os.Args[1] == "--version" || os.Args[1] == "-v") {
		fmt.Printf("platformctl %s (commit: %s, built: %s)\n", version, commit, builtAt)
		return
	}

	fmt.Fprintf(os.Stderr, "platformctl %s\n\nUsage:\n  platformctl version\n\nMore commands coming soon.\n", version)
	os.Exit(1)
}
