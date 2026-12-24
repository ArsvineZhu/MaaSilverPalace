package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

// OrderedLanguages keeps Simplified Chinese first so PI hosts (e.g. MaaSupport) default to zh_cn.
type OrderedLanguages map[string]string

func (m OrderedLanguages) MarshalJSON() ([]byte, error) {
	priority := []string{"zh_cn", "zh_tw", "en_us", "ja_jp", "ko_kr"}
	seen := make(map[string]bool, len(m))
	ordered := make([]string, 0, len(m))
	for _, k := range priority {
		if _, ok := m[k]; ok {
			ordered = append(ordered, k)
			seen[k] = true
		}
	}
	var extra []string
	for k := range m {
		if !seen[k] {
			extra = append(extra, k)
		}
	}
	slices.Sort(extra)
	ordered = append(ordered, extra...)

	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range ordered {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		vb, err := json.Marshal(m[k])
		if err != nil {
			return nil, err
		}
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(vb)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// OrderedDoc preserves deterministic top-level key ordering of PI v2 interface.json.
type OrderedDoc struct {
	InterfaceVersion int              `json:"interface_version"`
	Languages        OrderedLanguages `json:"languages"`
	Name             string           `json:"name"`
	Icon             string           `json:"icon,omitempty"`
	GitHub           string           `json:"github,omitempty"`
	Version          string           `json:"version"`
	License          string           `json:"license"`
	Description      string           `json:"description"`
	Contact          string           `json:"contact,omitempty"`
	Welcome          []string         `json:"welcome,omitempty"`
	MirrorChyanRID   string           `json:"mirrorchyan_rid,omitempty"`
	Multiplatform    bool             `json:"mirrorchyan_multiplatform,omitempty"`
	Controller       []map[string]any `json:"controller"`
	Resource         []map[string]any `json:"resource"`
	Agent            map[string]any   `json:"agent"`
	Group            []map[string]any `json:"group"`
	Task             []map[string]any `json:"task"`
	Option           map[string]any   `json:"option"`
	Preset           []map[string]any `json:"preset,omitempty"`
	Pretask          []map[string]any `json:"pretask,omitempty"`
}

func BuildControllers() []map[string]any {
	return []map[string]any{
		{
			"name":                "Win32-Background",
			"label":               "$controller.Win32-Background.label",
			"description":         "$controller.Win32-Background.description",
			"type":                "Win32",
			"display_short_side":  720,
			"permission_required": true,
			"win32": map[string]any{
				"class_regex":  "^UnrealWindow$",
				"window_regex": "^SilverPalace\\s*$",
				"screencap":    "FramePool",
				"mouse":        "SendMessageWithCursorPos",
				"keyboard":     "SendMessageWithCursorPos",
			},
		},
		{
			"name":                "Win32-Front",
			"label":               "$controller.Win32-Front.label",
			"description":         "$controller.Win32-Front.description",
			"type":                "Win32",
			"display_short_side":  720,
			"permission_required": true,
			"win32": map[string]any{
				"class_regex":  "^UnrealWindow$",
				"window_regex": "^SilverPalace\\s*$",
				"screencap":    "FramePool",
				"mouse":        "Seize",
				"keyboard":     "Seize",
			},
		},
		{
			"name":               "Linux-Gamescope",
			"label":              "$controller.Linux-Gamescope.label",
			"description":        "$controller.Linux-Gamescope.description",
			"type":               "Linux",
			"display_short_side": 720,
			"linux": map[string]any{
				"screencap":         "PipeWire",
				"pipewire_source":   "Gamescope",
				"input":             "Libei",
				"use_win32_vk_code": true,
			},
		},
		{
			"name":               "Linux-ScreenCast",
			"label":              "$controller.Linux-ScreenCast.label",
			"description":        "$controller.Linux-ScreenCast.description",
			"type":               "Linux",
			"display_short_side": 720,
			"linux": map[string]any{
				"screencap":         "PipeWire",
				"pipewire_source":   "Portal",
				"input":             "UInput",
				"use_win32_vk_code": true,
			},
		},
		{
			"name":               "MacOS-Background",
			"label":              "$controller.MacOS-Background.label",
			"description":        "$controller.MacOS-Background.description",
			"type":               "MacOS",
			"display_short_side": 720,
			"macos": map[string]any{
				"title_regex": "^SilverPalace\\s*$",
				"screencap":   "ScreenCaptureKit",
				"input":       "PostToPid",
			},
		},
		{
			"name":               "MacOS-Front",
			"label":              "$controller.MacOS-Front.label",
			"description":        "$controller.MacOS-Front.description",
			"type":               "MacOS",
			"display_short_side": 720,
			"macos": map[string]any{
				"title_regex": "^SilverPalace\\s*$",
				"screencap":   "ScreenCaptureKit",
				"input":       "GlobalEvent",
			},
		},
		{
			"name":               "ADB",
			"label":              "$controller.ADB.label",
			"description":        "$controller.ADB.description",
			"type":               "Adb",
			"display_short_side": 720,
			"adb":                map[string]any{},
		},
		{
			"name":               "PlayCover",
			"label":              "$controller.PlayCover.label",
			"description":        "$controller.PlayCover.description",
			"type":               "PlayCover",
			"display_short_side": 720,
			"playcover": map[string]any{
				"uuid": "maa.playcover",
			},
		},
	}
}

func BuildChannelOption() map[string]any {
	return map[string]any{
		"type":         "select",
		"label":        "$option.StartGame_Channel.label",
		"description":  "$option.StartGame_Channel.description",
		"default_case": "official_cn",
		"cases": []map[string]any{
			{
				"name":  "official_cn",
				"label": "$case.StartGame_Channel.official_cn.label",
				"pipeline_override": map[string]any{
					"SP_Launch_StartLauncher": map[string]any{
						"action": map[string]any{"param": map[string]any{"package": "Launcher.exe"}},
					},
				},
			},
			{
				"name":  "bilibili_cn",
				"label": "$case.StartGame_Channel.bilibili_cn.label",
				"pipeline_override": map[string]any{
					"SP_Launch_StartLauncher": map[string]any{
						"action": map[string]any{"param": map[string]any{"package": "Launcher.exe"}},
					},
				},
			},
			{
				"name":  "global",
				"label": "$case.StartGame_Channel.global.label",
				"pipeline_override": map[string]any{
					"SP_Launch_StartLauncher": map[string]any{
						"action": map[string]any{"param": map[string]any{"package": "Launcher.exe"}},
					},
				},
			},
		},
	}
}

func BuildPretaskModeOption() map[string]any {
	return map[string]any{
		"type":         "select",
		"label":        "$option.Pretask_Mode.label",
		"description":  "$option.Pretask_Mode.description",
		"default_case": "launch_launcher",
		"cases": []map[string]any{
			{
				"name":  "launch_launcher",
				"label": "$case.Pretask_Mode.launch_launcher.label",
			},
			{
				"name":  "launch_client",
				"label": "$case.Pretask_Mode.launch_client.label",
			},
			{
				"name":  "check_only",
				"label": "$case.Pretask_Mode.check_only.label",
			},
		},
	}
}

// UpgradeAndRender compiles an existing PI v2 interface.json into the pure-Go, multi-channel,
// multi-platform PI v2.13 document (supporting both source repo layout and flattened release root).
func UpgradeAndRender(sourcePath string, releaseFlat bool, versionOverride string) ([]byte, error) {
	raw, err := os.ReadFile(sourcePath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", sourcePath, err)
	}
	var doc OrderedDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", sourcePath, err)
	}

	doc.InterfaceVersion = 2
	doc.License = "AGPL-3.0"
	doc.Contact = "$project.contact"
	doc.Welcome = []string{"$project.welcome"}
	if doc.MirrorChyanRID == "" {
		doc.MirrorChyanRID = "MaaSilverPalace"
	}
	doc.Multiplatform = true
	if versionOverride != "" {
		doc.Version = versionOverride
	}

	agentExec := "{PROJECT_DIR}/../agent/maasp"
	if releaseFlat {
		agentExec = "agent/maasp"
	}
	doc.Agent = map[string]any{
		"child_exec": agentExec,
	}
	doc.Controller = BuildControllers()
	if releaseFlat {
		for i := range doc.Resource {
			rawPaths, ok := doc.Resource[i]["path"].([]any)
			if !ok {
				continue
			}
			outPaths := make([]string, 0, len(rawPaths))
			for _, item := range rawPaths {
				s, ok := item.(string)
				if !ok {
					continue
				}
				if after, trimmed := strings.CutPrefix(s, "{PROJECT_DIR}/"); trimmed {
					s = "./" + after
				}
				outPaths = append(outPaths, s)
			}
			doc.Resource[i]["path"] = outPaths
		}
	}
	if doc.Option == nil {
		doc.Option = map[string]any{}
	}
	doc.Option["StartGame_Channel"] = BuildChannelOption()
	doc.Option["Pretask_Mode"] = BuildPretaskModeOption()

	for i := range doc.Task {
		doc.Task[i]["controller"] = AllControllerNames
		if doc.Task[i]["name"] == "StartGame" {
			doc.Task[i]["option"] = []string{"StartGame_Channel", "StartGame_LaunchMode", "StartGame_MonthlyCard"}
		}
	}

	doc.Pretask = make([]map[string]any, 0, len(BuiltinPretasks))
	for _, pt := range BuiltinPretasks {
		entry := map[string]any{
			"name":          pt.Name,
			"label":         pt.Label,
			"description":   pt.Description,
			"exec":          agentExec,
			"args":          pt.Args,
			"default_check": pt.DefaultEnabled,
		}
		if len(pt.Options) > 0 {
			entry["option"] = pt.Options
		}
		doc.Pretask = append(doc.Pretask, entry)
	}

	if errs := ValidateSafeDefaults(doc); len(errs) > 0 {
		return nil, contract.NewFault(contract.ErrSafetyRedlineBlocked, fmt.Sprintf("interface.json redline violation: %v", errs))
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func ValidateSafeDefaults(doc OrderedDoc) []string {
	var errs []string
	groupNames := map[string]bool{}
	for _, g := range doc.Group {
		if n, ok := g["name"].(string); ok {
			groupNames[n] = true
		}
	}
	for _, spec := range BuiltinGroups {
		if !groupNames[spec.Name] {
			errs = append(errs, fmt.Sprintf("missing group %q", spec.Name))
		}
	}

	taskMap := map[string]map[string]any{}
	for _, t := range doc.Task {
		if n, ok := t["name"].(string); ok {
			taskMap[n] = t
		}
	}
	for _, spec := range BuiltinTasks {
		t, ok := taskMap[spec.Name]
		if !ok {
			errs = append(errs, fmt.Sprintf("missing task %q", spec.Name))
			continue
		}
		if t["entry"] != spec.Entry {
			errs = append(errs, fmt.Sprintf("task %q entry drift: got %v, want %s", spec.Name, t["entry"], spec.Entry))
		}
		if (spec.SpendsStamina || spec.SpendsFreeTime || spec.SpendsResources) && t["default_check"] == true {
			errs = append(errs, fmt.Sprintf("safety redline: task %q spends stamina/free-time/resources but default_check=true", spec.Name))
		}
	}

	for optName, wantDefault := range RedlineOptionDefaults {
		rawOpt, ok := doc.Option[optName].(map[string]any)
		if !ok {
			errs = append(errs, fmt.Sprintf("missing redline option %q", optName))
			continue
		}
		if rawOpt["default_case"] != wantDefault {
			errs = append(errs, fmt.Sprintf("option %q default_case=%v, want %q", optName, rawOpt["default_case"], wantDefault))
		}
	}

	for _, c := range doc.Controller {
		if c["type"] == "Win32" && c["permission_required"] != true {
			errs = append(errs, fmt.Sprintf("Win32 controller %v must set permission_required=true", c["name"]))
		}
		if name, ok := c["name"].(string); ok && !slices.Contains(AllControllerNames, name) {
			errs = append(errs, fmt.Sprintf("unregistered controller %q", name))
		}
	}
	return errs
}

func CompileOrCheck(sourcePath, outPath string, releaseFlat, checkOnly bool, versionOverride string) error {
	rendered, err := UpgradeAndRender(sourcePath, releaseFlat, versionOverride)
	if err != nil {
		return err
	}
	target := outPath
	if target == "" {
		target = sourcePath
	}
	if checkOnly {
		existing, rErr := os.ReadFile(target)
		if rErr != nil || !bytes.Equal(existing, rendered) {
			return fmt.Errorf("%s is out of sync with catalog (run `go run ./tools/ifgen`)", target)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.WriteFile(target, rendered, 0o644)
}
