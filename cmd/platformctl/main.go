package main

import (
	"os"

	"forgejo.metapatrol.local/platform/forge-operator/cmd/platformctl/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
