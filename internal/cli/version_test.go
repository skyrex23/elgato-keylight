package cli

import (
	"runtime/debug"
	"testing"
)

func TestBuildVersion(t *testing.T) {
	t.Run("the stamped version wins", func(t *testing.T) {
		stamp := Version
		defer func() { Version = stamp }()
		Version = "1.2.3"
		if got := BuildVersion(); got != "1.2.3" {
			t.Errorf("BuildVersion() = %q, want %q", got, "1.2.3")
		}
	})
	t.Run("the version is never empty", func(t *testing.T) {
		stamp := Version
		defer func() { Version = stamp }()
		for _, value := range []string{"", devVersion, "1.2.3"} {
			Version = value
			if got := BuildVersion(); got == "" {
				t.Errorf("BuildVersion() with the stamp %q is empty", value)
			}
		}
	})
}

func TestResolveVersion(t *testing.T) {
	tests := []struct {
		name  string
		stamp string
		info  *debug.BuildInfo
		ok    bool
		want  string
	}{
		{
			name:  "the stamp wins",
			stamp: "1.2.3",
			info:  &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}},
			ok:    true,
			want:  "1.2.3",
		},
		{
			name:  "the module version is used without a stamp",
			stamp: devVersion,
			info:  &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}},
			ok:    true,
			want:  "v0.1.0",
		},
		{
			name:  "the module version is used with an empty stamp",
			stamp: "",
			info:  &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}},
			ok:    true,
			want:  "v0.1.0",
		},
		{
			name:  "a development build is not a version",
			stamp: devVersion,
			info:  &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}},
			ok:    true,
			want:  devVersion,
		},
		{
			name:  "the revision is used without a module version",
			stamp: devVersion,
			info: &debug.BuildInfo{
				Main:     debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc1234"}},
			},
			ok:   true,
			want: "abc1234",
		},
		{
			name:  "the revision is used instead of a pseudo version",
			stamp: devVersion,
			info: &debug.BuildInfo{
				Main:     debug.Module{Version: "v0.0.0-20260101000000-abc1234"},
				Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc1234"}},
			},
			ok:   true,
			want: "abc1234",
		},
		{
			name:  "a pseudo version is used without a revision",
			stamp: devVersion,
			info:  &debug.BuildInfo{Main: debug.Module{Version: "v0.0.0-20260101000000-abc1234"}},
			ok:    true,
			want:  "v0.0.0-20260101000000-abc1234",
		},
		{
			name:  "an unknown build falls back to the development version",
			stamp: devVersion,
			info:  nil,
			ok:    false,
			want:  devVersion,
		},
		{
			name:  "an empty build falls back to the development version",
			stamp: "",
			info:  &debug.BuildInfo{},
			ok:    true,
			want:  devVersion,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveVersion(tt.stamp, tt.info, tt.ok); got != tt.want {
				t.Errorf("resolveVersion() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestVcsRevision(t *testing.T) {
	tests := []struct {
		name string
		info *debug.BuildInfo
		want string
	}{
		{
			name: "the revision of the repository",
			info: &debug.BuildInfo{
				Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc1234"}},
			},
			want: "abc1234",
		},
		{
			name: "an empty revision is skipped",
			info: &debug.BuildInfo{
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: ""},
					{Key: "vcs.revision", Value: "def5678"},
				},
			},
			want: "def5678",
		},
		{
			name: "a build without a revision",
			info: &debug.BuildInfo{
				Settings: []debug.BuildSetting{{Key: "vcs.time", Value: "2026-01-01T00:00:00Z"}},
			},
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := vcsRevision(tt.info); got != tt.want {
				t.Errorf("vcsRevision() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIsPseudoVersion(t *testing.T) {
	tests := []struct {
		name    string
		version string
		want    bool
	}{
		{name: "a pseudo version", version: "v0.0.0-20260101000000-abc1234", want: true},
		{name: "a dirty pseudo version", version: "v0.0.0-20260101000000-abc1234+dirty", want: true},
		{name: "a pseudo version with a revision prefix", version: "v1.2.4-0.20260101000000-abc1234", want: true},
		{
			name:    "a dirty pseudo version with a revision prefix",
			version: "v1.2.4-0.20260101000000-abc1234+dirty",
			want:    true,
		},
		{name: "a release version", version: "v0.1.0", want: false},
		{name: "a release candidate", version: "v1.2.3-rc1", want: false},
		{name: "a development build", version: "(devel)", want: false},
		{name: "a version without a prefix", version: "1.2.3", want: false},
		{name: "an empty version", version: "", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isPseudoVersion(tt.version); got != tt.want {
				t.Errorf("isPseudoVersion(%q) = %t, want %t", tt.version, got, tt.want)
			}
		})
	}
}
