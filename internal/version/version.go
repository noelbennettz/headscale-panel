// Package version carries the version printed by the panel and its API.
package version

// Version is replaced at build time with -ldflags "-X headscale-panel/internal/version.Version=vX.Y.Z".
var Version = "dev"
