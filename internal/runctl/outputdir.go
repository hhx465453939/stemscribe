package runctl

import (
	"strings"

	"github.com/hhx465453939/stemscribe/internal/fsutil"
)

// CheckOutputDir proves a directory can be created and written to before a run
// starts. Without this the failure surfaced after separation (minutes in), with
// the bundle half built and the user looking at a generic write error.
//
// An empty value is valid: it means "use <workdir>/libraries", which the layout
// already owns.
func CheckOutputDir(dir string) error {
	return fsutil.CheckWritableDir(strings.TrimSpace(dir))
}
