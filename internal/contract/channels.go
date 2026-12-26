package contract

import "strings"

// ChannelID 标识《白银之城》客户端分发渠道。
type ChannelID string

const (
	ChannelOfficialCN ChannelID = "official_cn"
	ChannelBilibiliCN ChannelID = "bilibili_cn"
	ChannelGlobal     ChannelID = "global"
)

func ParseChannelID(raw string) ChannelID {
	switch raw {
	case string(ChannelBilibiliCN), "bilibili", "bili":
		return ChannelBilibiliCN
	case string(ChannelGlobal), "en_us", "global_en":
		return ChannelGlobal
	default:
		return ChannelOfficialCN
	}
}

// ControllerKind 标识 MaaFramework 控制器后端类型。
type ControllerKind string

const (
	ControllerWin32     ControllerKind = "win32"
	ControllerLinux     ControllerKind = "linux"
	ControllerMacOS     ControllerKind = "macos"
	ControllerAdb       ControllerKind = "adb"
	ControllerPlayCover ControllerKind = "playcover"
	ControllerCloudWeb  ControllerKind = "cloud_web"
	ControllerCustom    ControllerKind = "custom"
)

func (k ControllerKind) IsAdbLike() bool {
	return k == ControllerAdb || k == ControllerPlayCover
}

// LocaleCode 表示归一化后的游戏界面语系标识（如 "zh_cn"、"en_us"、"ja_jp"）。
type LocaleCode string

const (
	LocaleZHCN LocaleCode = "zh_cn"
	LocaleZHTW LocaleCode = "zh_tw"
	LocaleENUS LocaleCode = "en_us"
	LocaleJAJP LocaleCode = "ja_jp"
	LocaleKOKR LocaleCode = "ko_kr"
)

func NormalizeLocale(raw string) LocaleCode {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return LocaleZHCN
	}
	norm := strings.ToLower(strings.ReplaceAll(trimmed, "-", "_"))
	switch norm {
	case "en", "en_us", "global", "global_en":
		return LocaleENUS
	case "zh", "zh_cn", "zh_hans", "cn":
		return LocaleZHCN
	case "zh_tw", "zh_hk", "zh_hant", "tw", "hk":
		return LocaleZHTW
	case "ja", "ja_jp", "jp", "global_jp":
		return LocaleJAJP
	case "ko", "ko_kr", "kr", "global_kr":
		return LocaleKOKR
	default:
		return LocaleCode(norm)
	}
}

// Envelope 是 CLI `--json` 输出的统一结构化响应包装。
type Envelope struct {
	OK       bool      `json:"ok"`
	Command  string    `json:"command"`
	Build    string    `json:"build"`
	Code     ErrorCode `json:"error_code,omitempty"`
	Error    string    `json:"error,omitempty"`
	ExitCode int       `json:"exit_code"`
	Data     any       `json:"data,omitempty"`
}
