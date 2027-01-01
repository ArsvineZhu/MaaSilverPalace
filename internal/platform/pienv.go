package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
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

// Paths 保存从 MXU / PI v2.13 环境变量或仓库根目录解析出的只读安装目录与可写用户数据目录。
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

// DiscoverPaths 解析安装目录、用户数据目录（PI_USER_DATA_DIR）、MaaFW 库目录及 PI v2.11+ 控制器/资源元数据。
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
		if !isDir(libDir) {
			if devLib := filepath.Join(installDir, "install", "maafw"); isDir(devLib) {
				libDir = devLib
			}
		}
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

// ResourceRoot 返回统一资源目录，同时兼容源码布局（<InstallDir>/assets/resource）与扁平化发布布局（<InstallDir>/resource）。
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

// ActiveLocale returns the language of the selected game resources.
func (p Paths) ActiveLocale() contract.LocaleCode {
	for _, v := range slices.Backward(p.Resource.Path) {
		seg := strings.TrimSpace(filepath.Base(filepath.FromSlash(v)))
		if seg != "" && seg != "." && seg != "base" {
			return contract.NormalizeLocale(seg)
		}
	}
	if p.Resource.Name != "" {
		return contract.NormalizeLocale(p.Resource.Name)
	}
	return contract.NormalizeLocale(p.ClientLanguage)
}

// ClientLocale returns the language used for messages shown to the player.
func (p Paths) ClientLocale() contract.LocaleCode {
	if p.ClientLanguage != "" {
		return contract.NormalizeLocale(p.ClientLanguage)
	}
	return p.ActiveLocale()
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
		if isFile(filepath.Join(dir, "interface.json")) && isDir(filepath.Join(dir, "resource")) && isDir(filepath.Join(dir, "data")) {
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
		if isFile(filepath.Join(dir, "go.mod")) ||
			isFile(filepath.Join(dir, "assets", "interface.json")) ||
			(isFile(filepath.Join(dir, "interface.json")) && isDir(filepath.Join(dir, "data"))) {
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
