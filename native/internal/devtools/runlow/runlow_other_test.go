//go:build !windows

package runlow

import (
	"fmt"
	"os"
)

func runPlatformTestHelper(mode string) int {
	fmt.Fprintf(os.Stderr, "unknown helper mode %q\n", mode)
	return 2
}
