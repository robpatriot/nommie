// Command deployer answers the commands of the deployer's image, and the
// questions of the scripts: package internal/deployer.
package main

import (
	"context"
	"os"

	"github.com/robpatriot/nommie/internal/deployer"
)

func main() {
	os.Exit(deployer.Main(context.Background(), os.Args[1:], os.Environ(), os.Stdin, os.Stdout, os.Stderr))
}
