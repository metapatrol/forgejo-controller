package main

import (
	"os"

	"forgejo.metapatrol.local/platform/forge-operator/cmd/forgectl/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
