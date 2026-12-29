package cli

import (
	"runtime/debug"
	"testing"
)

func TestResolveVersion(t *testing.T) {
	t.Run("the build stamp wins", func(t *testing.T) {
		info := &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}}
		if got := resolveVersion("1.2.3", info, true); got != "1.2.3" {
			t.Errorf("resolveVersion() = %q, want %q", got, "1.2.3")
		}
	})
	t.Run("the module version is used without a stamp", func(t *testing.T) {
		info := &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}}
		if got := resolveVersion(devVersion, info, true); got != "v0.1.0" {
			t.Errorf("resolveVersion() = %q, want %q", got, "v0.1.0")
		}
	})
	t.Run("a development build is not a version", func(t *testing.T) {
		info := &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}
		if got := resolveVersion(devVersion, info, true); got != devVersion {
			t.Errorf("resolveVersion() = %q, want %q", got, devVersion)
		}
	})
	t.Run("the revision is used without a module version", func(t *testing.T) {
		info := &debug.BuildInfo{
			Main:     debug.Module{Version: "(devel)"},
			Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc1234"}},
		}
		if got := resolveVersion(devVersion, info, true); got != "abc1234" {
			t.Errorf("resolveVersion() = %q, want %q", got, "abc1234")
		}
	})
	t.Run("the revision is used instead of a pseudo version", func(t *testing.T) {
		info := &debug.BuildInfo{
			Main:     debug.Module{Version: "v0.0.0-20260101000000-abc1234"},
			Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc1234"}},
		}
		if got := resolveVersion(devVersion, info, true); got != "abc1234" {
			t.Errorf("resolveVersion() = %q, want %q", got, "abc1234")
		}
	})
	t.Run("a pseudo version is used without a revision", func(t *testing.T) {
		info := &debug.BuildInfo{Main: debug.Module{Version: "v0.0.0-20260101000000-abc1234"}}
		if got := resolveVersion(devVersion, info, true); got != "v0.0.0-20260101000000-abc1234" {
			t.Errorf("resolveVersion() = %q, want the pseudo version", got)
		}
	})
	t.Run("an unknown build falls back to the development version", func(t *testing.T) {
		if got := resolveVersion(devVersion, nil, false); got != devVersion {
			t.Errorf("resolveVersion() = %q, want %q", got, devVersion)
		}
		if got := resolveVersion("", &debug.BuildInfo{}, true); got != devVersion {
			t.Errorf("resolveVersion() = %q, want %q", got, devVersion)
		}
	})
}

func TestBuildVersionIsNeverEmpty(t *testing.T) {
	stamp := Version
	defer func() { Version = stamp }()
	for _, value := range []string{"", devVersion, "1.2.3"} {
		Version = value
		if got := BuildVersion(); got == "" {
			t.Errorf("BuildVersion() with stamp %q is empty", value)
		}
	}
}

func TestPseudoVersionIsRecognized(t *testing.T) {
	for _, version := range []string{
		"v0.0.0-20260101000000-abc1234",
		"v0.0.0-20260101000000-abc1234+dirty",
		"v1.2.4-0.20260101000000-abc1234",
		"v1.2.4-0.20260101000000-abc1234+dirty",
	} {
		if !isPseudoVersion(version) {
			t.Errorf("isPseudoVersion(%q) = false, want true", version)
		}
	}
	for _, version := range []string{"v0.1.0", "v1.2.3-rc1", "(devel)", "", "1.2.3"} {
		if isPseudoVersion(version) {
			t.Errorf("isPseudoVersion(%q) = true, want false", version)
		}
	}
}
