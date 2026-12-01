package proton

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// LatestStatus captures the local vs upstream state of a rolling Latest track.
type LatestStatus struct {
	Kind             VariantKind
	LatestDir        string
	Installed        bool
	InstalledVersion string
	Latest           *Release
	NeedsUpdate      bool
	CheckedAt        time.Time
	Err              error
}

// InstalledVersion reads the upstream version tag recorded in <protonDir>/version.
func InstalledVersion(protonDir string) string {
	data, err := os.ReadFile(filepath.Join(protonDir, "version"))
	if err != nil {
		return ""
	}
	fields := strings.Fields(string(data))
	if len(fields) < 2 {
		return ""
	}
	return fields[1]
}

// NormalizeVersion normalizes release tags and `version` file strings for comparison.
func NormalizeVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	v = strings.TrimPrefix(v, "v")
	for _, tok := range []string{"GE-Proton", "dwproton-", "DW-Proton-"} {
		v = strings.ReplaceAll(v, tok, "")
	}
	v = strings.TrimRight(v, "+")
	return strings.Trim(v, "-")
}

// RewriteCompatibilityToolVDF writes a Valve compatibilitytool.vdf declaring displayName.
func RewriteCompatibilityToolVDF(protonDir, displayName string) error {
	content := fmt.Sprintf(`"compatibilitytools"
{
  "compat_tools"
  {
    %q
    {
      "install_path" "."
      "display_name" %q
      "from_oslist"  "windows"
      "to_oslist"    "linux"
    }
  }
}
`, displayName, displayName)
	return os.WriteFile(filepath.Join(protonDir, "compatibilitytool.vdf"), []byte(content), 0o644)
}

// FindInstalledPath locates an installed non-Latest directory matching rel across searchDirs.
func FindInstalledPath(searchDirs []string, rel Release) string {
	isLatestName := func(name string) bool {
		for _, v := range Variants {
			if strings.EqualFold(name, v.LatestDirName) {
				return true
			}
		}
		return false
	}

	for _, dir := range searchDirs {
		for _, candidate := range []string{rel.TagName, rel.DisplayName} {
			if candidate == "" {
				continue
			}
			p := filepath.Join(dir, candidate)
			if Validate(p) == nil {
				return p
			}
		}
	}

	tagLower := strings.ToLower(rel.TagName)
	dispLower := strings.ToLower(rel.DisplayName)
	targetNorm := NormalizeVersion(rel.TagName)
	for _, dir := range searchDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() && entry.Type()&os.ModeSymlink == 0 {
				continue
			}
			if isLatestName(entry.Name()) {
				continue
			}
			full := filepath.Join(dir, entry.Name())
			nameLower := strings.ToLower(entry.Name())
			if matchVersionBoundary(nameLower, tagLower) || matchVersionBoundary(nameLower, dispLower) {
				if Validate(full) == nil {
					return full
				}
				continue
			}
			if targetNorm != "" && Validate(full) == nil {
				if iv := InstalledVersion(full); matchesVariantVersion(rel.Kind, iv) && NormalizeVersion(iv) == targetNorm {
					return full
				}
			}
		}
	}
	return ""
}

func matchesVariantVersion(kind VariantKind, ver string) bool {
	lower := strings.ToLower(strings.TrimSpace(ver))
	for _, v := range Variants {
		if v.Kind == kind {
			continue
		}
		if v.TagPrefix != "" && strings.Contains(lower, strings.ToLower(v.TagPrefix)) {
			return false
		}
		if strings.Contains(lower, strings.ToLower(v.Label)) {
			return false
		}
	}
	return true
}

func matchVersionBoundary(haystack, needle string) bool {
	if needle == "" {
		return false
	}
	idx := strings.Index(haystack, needle)
	if idx < 0 {
		return false
	}
	end := idx + len(needle)
	// Avoid matching a prefix of a longer number such as GE-Proton9-1 matching GE-Proton9-10.
	if end < len(haystack) && haystack[end] >= '0' && haystack[end] <= '9' {
		return false
	}
	return true
}

// VersionMatches reports whether an installed version string matches tagName after normalization.
func VersionMatches(installedVer, tagName string) bool {
	installed := NormalizeVersion(installedVer)
	target := NormalizeVersion(tagName)
	return installed != "" && target != "" && installed == target
}

// IsVersionInstalled reports whether protonDir is a valid installation matching tagName.
func IsVersionInstalled(protonDir, tagName string) bool {
	if Validate(protonDir) != nil {
		return false
	}
	return VersionMatches(InstalledVersion(protonDir), tagName)
}

// HasOutdatedVariant reports whether an older build of kind is installed without latest itself present.
func HasOutdatedVariant(installed []Installation, searchDirs []string, kind VariantKind, latest Release) bool {
	if latest.TagName == "" {
		return false
	}
	if FindInstalledPath(searchDirs, latest) != "" {
		return false
	}
	spec, ok := SpecForKind(kind)
	if !ok {
		return false
	}
	targetNorm := NormalizeVersion(latest.TagName)
	hasVariant := false
	for _, p := range installed {
		if targetNorm != "" && NormalizeVersion(InstalledVersion(p.Path)) == targetNorm {
			return false
		}
		if spec.NameToken != "" && strings.Contains(strings.ToLower(p.Name), spec.NameToken) {
			hasVariant = true
		}
	}
	return hasVariant
}

// CheckLatestUpdate compares the local rolling Latest directory against upstream.
func CheckLatestUpdate(ctx context.Context, managedDir string, kind VariantKind) LatestStatus {
	spec, ok := SpecForKind(kind)
	if !ok {
		return LatestStatus{Kind: kind, Err: fmt.Errorf("unknown proton variant %q", kind), CheckedAt: time.Now()}
	}
	latestDir := filepath.Join(managedDir, spec.LatestDirName)
	installed := Validate(latestDir) == nil
	installedVer := ""
	if installed {
		installedVer = InstalledVersion(latestDir)
	}

	rel, err := FetchLatestRelease(ctx, kind)
	if err != nil {
		return LatestStatus{
			Kind:             kind,
			LatestDir:        latestDir,
			Installed:        installed,
			InstalledVersion: installedVer,
			CheckedAt:        time.Now(),
			Err:              err,
		}
	}

	needsUpdate := !installed || !VersionMatches(installedVer, rel.TagName)

	return LatestStatus{
		Kind:             kind,
		LatestDir:        latestDir,
		Installed:        installed,
		InstalledVersion: installedVer,
		Latest:           &rel,
		NeedsUpdate:      needsUpdate,
		CheckedAt:        time.Now(),
	}
}
