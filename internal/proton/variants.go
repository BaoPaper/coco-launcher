package proton

import (
	"path/filepath"
	"runtime"
	"strings"
)

// VariantKind identifies a supported downloadable Proton distribution.
type VariantKind string

const (
	VariantDW VariantKind = "dw"
	VariantGE VariantKind = "ge"
)

// VariantSpec defines upstream release endpoints and naming conventions for a Proton distribution.
type VariantSpec struct {
	Kind          VariantKind
	Label         string
	LatestDirName string
	LatestAPI     string
	ReleasesAPI   string
	TagPrefix     string
	DisplayPrefix string
	NameToken     string
	ArchiveExts   []string
	MinMajor      int
	MinMinor      int
}

// Variants lists the supported Proton distributions in UI display order.
var Variants = []VariantSpec{
	{
		Kind:          VariantDW,
		Label:         "DW-Proton",
		LatestDirName: "DW-Proton Latest",
		LatestAPI:     "https://dawn.wine/api/v1/repos/dawn-winery/dwproton/releases/latest",
		ReleasesAPI:   "https://dawn.wine/api/v1/repos/dawn-winery/dwproton/releases",
		TagPrefix:     "dwproton-",
		DisplayPrefix: "DW-Proton-",
		NameToken:     "dw",
		ArchiveExts:   dwArchiveExts(),
	},
	{
		Kind:          VariantGE,
		Label:         "GE-Proton",
		LatestDirName: "GE-Proton Latest",
		LatestAPI:     "https://api.github.com/repos/GloriousEggroll/proton-ge-custom/releases/latest",
		ReleasesAPI:   "https://api.github.com/repos/GloriousEggroll/proton-ge-custom/releases",
		TagPrefix:     "GE-Proton",
		NameToken:     "ge-proton",
		ArchiveExts:   []string{".tar.gz", ".tar.xz"},
		MinMajor:      9,
		MinMinor:      1,
	},
}

func dwArchiveExts() []string {
	if runtime.GOARCH == "arm64" {
		return []string{"aarch64.tar.xz", "arm64.tar.xz", ".tar.xz"}
	}
	return []string{"x86_64.tar.xz"}
}

// SpecForKind returns the variant configuration for kind.
func SpecForKind(kind VariantKind) (VariantSpec, bool) {
	for _, v := range Variants {
		if v.Kind == kind {
			return v, true
		}
	}
	return VariantSpec{}, false
}

// LatestKindForPath reports which managed Latest variant protonPath points to, if any.
func LatestKindForPath(managedDir, protonPath string) (VariantKind, bool) {
	if strings.TrimSpace(managedDir) == "" || strings.TrimSpace(protonPath) == "" {
		return "", false
	}
	cleanTarget := filepath.Clean(protonPath)
	for _, v := range Variants {
		if filepath.Clean(filepath.Join(managedDir, v.LatestDirName)) == cleanTarget {
			return v.Kind, true
		}
	}
	return "", false
}
