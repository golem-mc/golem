package servertest

import (
	"flag"
	"os"
	"runtime"
	"strconv"
	"testing"
)

const testsPerCPU = 12

const maxParallel = 48

func RunMain(m *testing.M) int {
	flag.Parse()
	given := false
	flag.Visit(func(f *flag.Flag) { given = given || f.Name == "test.parallel" })
	if !given {
		n := min(testsPerCPU*runtime.GOMAXPROCS(0), maxParallel)
		if err := flag.Set("test.parallel", strconv.Itoa(n)); err != nil {
			panic(err)
		}
	}
	var err error
	regionFixtureDir, err = os.MkdirTemp("", "servertest-regions-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(regionFixtureDir)
	return m.Run()
}
