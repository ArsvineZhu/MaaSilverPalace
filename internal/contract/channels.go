package contract

// ChannelID identifies the Silver Palace client distribution channel.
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

// ControllerKind identifies the MaaFramework controller backend family.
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

// LocaleCode represents a supported game UI locale.
type LocaleCode string

const (
	LocaleZHCN LocaleCode = "zh_cn"
	LocaleENUS LocaleCode = "en_us"
)

func NormalizeLocale(raw string) LocaleCode {
	switch raw {
	case "en_us", "en-US", "en", "Global-EN":
		return LocaleENUS
	default:
		return LocaleZHCN
	}
}

// Envelope is the unified structured --json CLI response wrapper.
type Envelope struct {
	OK       bool      `json:"ok"`
	Command  string    `json:"command"`
	Build    string    `json:"build"`
	Code     ErrorCode `json:"error_code,omitempty"`
	Error    string    `json:"error,omitempty"`
	ExitCode int       `json:"exit_code"`
	Data     any       `json:"data,omitempty"`
}
