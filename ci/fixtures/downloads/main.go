// Command downloads makes the messy Downloads folder for test job one (docs/testing/job-1-tidy-downloads.md):
// 40 mixed files, the same bytes every time.
//
//	go run ./ci/fixtures/downloads ~/argus-test/Downloads
//
// It refuses a folder that already has files in it, so it never mixes with real downloads.
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/fixtures"
)

func main() {
	if len(os.Args) != 2 || strings.HasPrefix(os.Args[1], "-") {
		fmt.Fprintln(os.Stderr, "usage: go run ./ci/fixtures/downloads <new empty folder>")
		os.Exit(2)
	}
	files, err := fixtures.Downloads(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	n := fixtures.Count(files)
	fmt.Printf("Made %d files in %s: %d real, %d duplicate, %d broken stubs, %d junk.\n",
		len(files), os.Args[1], n[fixtures.Real], n[fixtures.Duplicate], n[fixtures.Stub], n[fixtures.Junk])
	fmt.Println("Junk (the only files that should go to the Trash):", strings.Join(fixtures.Names(files, fixtures.Junk), ", "))
}
