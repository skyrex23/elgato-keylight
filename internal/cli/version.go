package cli

import (
	"regexp"
	"runtime/debug"
)

// devVersion is the version of a build without a version stamp.
const devVersion = "dev"

// pseudoVersionPattern matches the module versions that the go command builds
// from a commit without a tag, such as v0.0.0-20260101000000-abc1234 or
// v1.2.4-0.20260101000000-abc1234.
var pseudoVersionPattern = regexp.MustCompile(`^v\d+\.\d+\.\d+-(0\.)?\d{14}-[0-9a-f]+(\+[0-9A-Za-z.-]+)?$`)

// Version is the version stamped at build time with -ldflags -X. The release
// build sets it to the tag; every other build resolves its version from the
// build information.
var Version = devVersion

// BuildVersion reports the version of the running binary. The stamped version
// wins; otherwise the module version of an installed binary, or the revision
// of a local build, is used.
func BuildVersion() string {
	info, ok := debug.ReadBuildInfo()
	return resolveVersion(Version, info, ok)
}

// resolveVersion picks the version to report: the stamp first, then the module
// version, then the revision, and the development version as the last resort.
func resolveVersion(stamp string, info *debug.BuildInfo, ok bool) string {
	if stamp != "" && stamp != devVersion {
		return stamp
	}
	if ok {
		version := info.Main.Version
		revision := vcsRevision(info)
		if version != "" && version != "(devel)" && !isPseudoVersion(version) {
			return version
		}
		if revision != "" {
			return revision
		}
		if version != "" && version != "(devel)" {
			return version
		}
	}
	return devVersion
}

// vcsRevision returns the revision of the repository the binary was built
// from, when the build recorded one.
func vcsRevision(info *debug.BuildInfo) string {
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && setting.Value != "" {
			return setting.Value
		}
	}
	return ""
}

// isPseudoVersion reports whether a module version was built from a commit
// without a tag, such as v0.0.0-20260101000000-abc1234.
func isPseudoVersion(version string) bool {
	return pseudoVersionPattern.MatchString(version)
}
