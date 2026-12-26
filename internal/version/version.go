// Package version holds the build identity of the binary.
package version

import (
	"fmt"
	"runtime"
)

// Version is the semantic version of metasucherengine.
// Version is a var on purpose: release builds override it with
// -ldflags "-X metasucherengine/internal/version.Version=<tag>".
var Version = "0.1.0"

// UserAgent identifies this instance towards the engines that accept a
// suffix; it never replaces the browser identity, only decorates it.
var UserAgent = "metasucherengine/" + Version

// String returns a human readable build string.
func String() string {
	return fmt.Sprintf("metasucherengine %s (%s %s/%s)", Version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
}
