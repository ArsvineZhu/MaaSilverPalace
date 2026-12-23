package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

type PIControllerInfo struct {
	Name               string   `json:"name"`
	Type               string   `json:"type"`
	DisplayShortSide   int      `json:"display_short_side"`
	PermissionRequired bool     `json:"permission_required"`
	AttachResourcePath []string `json:"attach_resource_path"`
}

type PIResourceInfo struct {
	Name string   `json:"name"`
	Path []string `json:"path"`
}

// Paths holds the separated read-only InstallDir and writable UserDataDir
// discovered from MXU / PI v2.13 environment variables or repository root.
type Paths struct {
	InstallDir     string
	UserDataDir    string
	MaaFWLibDir    string
	ClientName     string
	ClientVersion  string
	ClientLanguage string
	Controller     PIControllerInfo
	Resource       PIResourceInfo
}

// DiscoverPaths resolves InstallDir, UserDataDir (via PI_USER_DATA_DIR), MaaFWLibDir,
// and PI v2.11+ controller/resource metadata.
func DiscoverPaths(explicitInstallDir, explicitUserDir string) Paths {
	installDir := explicitInstallDir
	if installDir == "" {
		installDir = detectInstallRoot()
	}
	absInstall, err := filepath.Abs(installDir)
	if err == nil {
		installDir = absInstall
	}

	userDir := explicitUserDir
	if userDir == "" {
		if envUser := strings.TrimSpace(os.Getenv("PI_USER_DATA_DIR")); envUser != "" && filepath.IsAbs(envUser) {
			userDir = envUser
		} else {
			userDir = installDir
		}
	}
	if absUser, err := filepath.Abs(userDir); err == nil {
		userDir = absUser
	}

	libDir := strings.TrimSpace(os.Getenv("MAAFW_BINARY_PATH"))
	if libDir == "" {
		libDir = filepath.Join(installDir, "maafw")
	}
	if absLib, err := filepath.Abs(libDir); err == nil {
		libDir = absLib
	}

	var ctrlInfo PIControllerInfo
	if rawCtrl := strings.TrimSpace(os.Getenv("PI_CONTROLLER")); rawCtrl != "" {
		_ = json.Unmarshal([]byte(rawCtrl), &ctrlInfo)
	}
	var resInfo PIResourceInfo
	if rawRes := strings.TrimSpace(os.Getenv("PI_RESOURCE")); rawRes != "" {
		_ = json.Unmarshal([]byte(rawRes), &resInfo)
	}

	return Paths{
		InstallDir:     installDir,
		UserDataDir:    userDir,
		MaaFWLibDir:    libDir,
		ClientName:     strings.TrimSpace(os.Getenv("PI_CLIENT_NAME")),
		ClientVersion:  strings.TrimSpace(os.Getenv("PI_CLIENT_VERSION")),
		ClientLanguage: strings.TrimSpace(os.Getenv("PI_CLIENT_LANGUAGE")),
		Controller:     ctrlInfo,
		Resource:       resInfo,
	}
}

func (p Paths) InstallPath(elem ...string) string {
	return filepath.Join(append([]string{p.InstallDir}, elem...)...)
}

func (p Paths) UserDataPath(elem ...string) string {
	return filepath.Join(append([]string{p.UserDataDir}, elem...)...)
}

// ResourceRoot returns the unified resource directory supporting both source layout
// (<InstallDir>/assets/resource) and flattened release layout (<InstallDir>/resource).
func (p Paths) ResourceRoot() string {
	relRoot := filepath.Join(p.InstallDir, "resource")
	if isDir(relRoot) {
		return relRoot
	}
	return filepath.Join(p.InstallDir, "assets", "resource")
}

func (p Paths) DataPath(elem ...string) string {
	return filepath.Join(append([]string{p.InstallDir, "data"}, elem...)...)
}

func (p Paths) ActiveLocale() contract.LocaleCode {
	if strings.EqualFold(p.Resource.Name, "Global-EN") {
		return contract.LocaleENUS
	}
	if p.ClientLanguage != "" {
		return contract.NormalizeLocale(p.ClientLanguage)
	}
	return contract.LocaleZHCN
}

func (p Paths) ControllerKind() contract.ControllerKind {
	if strings.EqualFold(p.Controller.Name, "CloudWeb") {
		return contract.ControllerCloudWeb
	}
	switch strings.ToLower(strings.TrimSpace(p.Controller.Type)) {
	case "win32":
		return contract.ControllerWin32
	case "linux":
		return contract.ControllerLinux
	case "macos":
		return contract.ControllerMacOS
	case "adb":
		return contract.ControllerAdb
	case "playcover", "play_cover":
		return contract.ControllerPlayCover
	case "":
		return defaultOSControllerKind()
	default:
		return contract.ControllerCustom
	}
}

func detectInstallRoot() string {
	if exe, err := os.Executable(); err == nil {
		if root, ok := walkUpForReleaseBundle(filepath.Dir(exe)); ok {
			return root
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		if root, ok := walkUpForMarker(cwd); ok {
			return root
		}
	}
	if exe, err := os.Executable(); err == nil {
		if root, ok := walkUpForMarker(filepath.Dir(exe)); ok {
			return root
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return "."
}

func walkUpForReleaseBundle(start string) (string, bool) {
	dir := start
	for range 3 {
		if isFile(filepath.Join(dir, "interface.json")) && isDir(filepath.Join(dir, "resource")) {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", false
}

func walkUpForMarker(start string) (string, bool) {
	dir := start
	for range 6 {
		if isFile(filepath.Join(dir, "interface.json")) || isFile(filepath.Join(dir, "assets", "interface.json")) || isFile(filepath.Join(dir, "go.mod")) {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", false
}

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}
