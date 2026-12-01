package proton

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxVersionFileBytes = 4096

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
	p := filepath.Join(protonDir, "version")
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxVersionFileBytes))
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
	vdfPath := filepath.Join(protonDir, "compatibilitytool.vdf")
	if err := os.Remove(vdfPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.WriteFile(vdfPath, []byte(content), 0o644)
}

// IndexedInstallation caches a discovered Proton directory and its parsed version string.
type IndexedInstallation struct {
	Name       string
	Path       string
	CleanPath  string
	Version    string
	IsLatest   bool
}

// InstalledIndex holds pre-scanned Proton installations for fast in-memory matching.
type InstalledIndex struct {
	entries []IndexedInstallation
}

// BuildInstalledIndex builds an in-memory lookup index from discovered installations,
// reading each installation's version file once.
func BuildInstalledIndex(installations []Installation) InstalledIndex {
	entries := make([]IndexedInstallation, 0, len(installations))
	for _, inst := range installations {
		clean := filepath.Clean(inst.Path)
		entries = append(entries, IndexedInstallation{
			Name:      inst.Name,
			Path:      inst.Path,
			CleanPath: clean,
			Version:   InstalledVersion(clean),
			IsLatest:  isLatestDirName(inst.Name),
		})
	}
	return InstalledIndex{entries: entries}
}

// LookupPath returns whether cleanPath is in the index along with its cached version string.
func (idx InstalledIndex) LookupPath(dir string) (version string, ok bool) {
	clean := filepath.Clean(dir)
	for _, e := range idx.entries {
		if e.CleanPath == clean {
			return e.Version, true
		}
	}
	return "", false
}

// FindReleasePath locates an installed non-Latest directory matching rel in the index.
func (idx InstalledIndex) FindReleasePath(rel Release) string {
	for _, e := range idx.entries {
		if e.IsLatest {
			continue
		}
		if (rel.TagName != "" && e.Name == rel.TagName) || (rel.DisplayName != "" && e.Name == rel.DisplayName) {
			return e.Path
		}
	}

	tagLower := strings.ToLower(rel.TagName)
	dispLower := strings.ToLower(rel.DisplayName)
	targetNorm := NormalizeVersion(rel.TagName)
	for _, e := range idx.entries {
		if e.IsLatest {
			continue
		}
		nameLower := strings.ToLower(e.Name)
		if matchVersionBoundary(nameLower, tagLower) || matchVersionBoundary(nameLower, dispLower) {
			return e.Path
		}
		if targetNorm != "" && matchesVariantVersion(rel.Kind, e.Version) && NormalizeVersion(e.Version) == targetNorm {
			return e.Path
		}
	}
	return ""
}

// HasOutdatedVariant reports whether an older build of kind is installed without latest itself present.
func (idx InstalledIndex) HasOutdatedVariant(kind VariantKind, latest Release) bool {
	if latest.TagName == "" {
		return false
	}
	if idx.FindReleasePath(latest) != "" {
		return false
	}
	spec, ok := SpecForKind(kind)
	if !ok {
		return false
	}
	targetNorm := NormalizeVersion(latest.TagName)
	hasVariant := false
	for _, e := range idx.entries {
		if targetNorm != "" && NormalizeVersion(e.Version) == targetNorm {
			return false
		}
		if spec.NameToken != "" && strings.Contains(strings.ToLower(e.Name), spec.NameToken) {
			hasVariant = true
		}
	}
	return hasVariant
}

func isLatestDirName(name string) bool {
	for _, v := range Variants {
		if strings.EqualFold(name, v.LatestDirName) {
			return true
		}
	}
	return false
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
