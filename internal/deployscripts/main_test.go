package deployscripts_test

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/robpatriot/nommie/internal/deployer"
)

// TestMain is the deployer's program when the test binary was started under
// its name (installProgram): so nothing is compiled during a test, and Go's
// test cache sees a change to the program. Otherwise it runs twice as many of the package's tests at once as Go would.
// Most wait on a script that sleeps between its questions, so with one for
// each core the cores stand idle. A -parallel given on the command line is
// kept.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == "deployer" {
		os.Exit(deployer.Main(context.Background(), os.Args[1:], os.Environ(), os.Stdin, os.Stdout, os.Stderr))
	}
	flag.Parse()
	given := false
	flag.Visit(func(f *flag.Flag) { given = given || f.Name == "test.parallel" })
	if !given {
		if err := flag.Set("test.parallel", fmt.Sprint(2*runtime.GOMAXPROCS(0))); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}
