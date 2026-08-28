// kubectl-platform is a kubectl plugin for the platform-operator's CRDs.
//
// Installed as "kubectl-platform" on PATH, kubectl exposes it as
// "kubectl platform <command>". It authenticates the same way kubectl does —
// through the kubeconfig — and reads the CRDs straight from the Kubernetes API,
// so it needs no credentials of its own and is bound by the caller's RBAC.
//
// It is deliberately not a second "kubectl get": every command answers a
// question that spans resources, which is the part plain kubectl cannot do.
package main

import (
	"os"

	"forgejo.metapatrol.local/platform/platform-operator/cmd/kubectl-platform/cmd"
)

// Populated at build time via -ldflags "-X main.version=... -X main.commit=...".
var (
	version = "dev"
	commit  = "unknown"
	builtAt = "unknown"
)

func main() {
	cmd.SetVersion(version, commit, builtAt)
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
