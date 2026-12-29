// byz is the operator command line for a Byzantine install. It creates
// orgs, IAM clients, email senders and pay keys on the install a profile
// names, and nowhere else.
//
// The main package lives in cmd/byz so `go install` names the binary byz.
// A main package at the module root would be named byz-cli.
package main

import (
	"os"

	"github.com/Syluxso/byz-cli/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		os.Exit(1)
	}
}
