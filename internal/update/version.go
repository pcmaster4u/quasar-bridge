// Package update holds the build version. Self-update and voice recovery were
// removed in bridge-next; the package path stays because release builds set
// Version with -ldflags "-X quasarbridge/internal/update.Version=...".
package update

// Version is set by the release build; unversioned binaries remain development builds.
var Version = "dev"
