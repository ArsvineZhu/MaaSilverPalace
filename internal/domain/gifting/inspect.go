package gifting

import (
	"encoding/json"
	"image"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type GiftPreference string

const (
	PrefLiked    GiftPreference = "liked"
	PrefNeutral  GiftPreference = "neutral"
	PrefDisliked GiftPreference = "disliked"
)

type GiftRarity string

const (
	RarityHigh    GiftRarity = "high"
	RarityLow     GiftRarity = "low"
	RarityUnknown GiftRarity = "unknown"
)

type GiftSlotInfo struct {
	Index      int
	Center     [2]int
	Empty      bool
	Preference GiftPreference
	Rarity     GiftRarity
	HeartPx    int
	GoldPx     int
	PurplePx   int
	BarMaxV    uint8
}

// InspectGiftSlot 基于亮度、底部稀有度色条均值、左上角喜爱红心 HSV 与底部 6px 稀有度色条 HSV 判定礼物槽位状态（高稀有金 / 低稀有紫 / 暗灰忌口）。
// 已对照 13g_gift_drawer.png 实测校对槽位几何 (x0=72, dx=64, cy=584) 与空槽色条均值阈值。
func InspectGiftSlot(img *image.RGBA, index int, lay Layout) GiftSlotInfo {
	gb := lay.GiftBar
	cx := gb.X0 + index*gb.DX
	info := GiftSlotInfo{
		Index:      index,
		Center:     [2]int{cx, gb.CY},
		Preference: PrefNeutral,
		Rarity:     RarityUnknown,
	}
	if img == nil {
		info.Empty = true
		return info
	}
	emptyROI := contract.Rect{
		X: cx - gb.EmptyHalfW,
		Y: gb.EmptyY0,
		W: gb.EmptyHalfW + gb.EmptyHalfW,
		H: gb.EmptyH,
	}
	if vision.MeanLuma(img, emptyROI) <= gb.EmptyLumaMax {
		info.Empty = true
		return info
	}
	// 实机半透明背景 luma 可达 35~38，亮背景下甚至可 >=48；需联合检验底边稀有度条绝对亮度与底缘外跌落幅度（13g/13h 实测占槽跌落 >=23.7，空槽 <=9.0）
	rarityROI := contract.Rect{X: cx + gb.RarityDX, Y: gb.RarityY0, W: gb.RarityW, H: gb.RarityH}
	barMean := meanStripMaxRGB(img, contract.Rect{X: cx - 16, Y: gb.RarityY0 + 4, W: 32, H: 2})
	outMean := meanStripMaxRGB(img, contract.Rect{X: cx - 16, Y: gb.RarityY0 + 8, W: 32, H: 2})
	if barMean < 48.0 || (barMean-outMean) < 18.0 {
		info.Empty = true
		return info
	}
	heartROI := contract.Rect{X: cx + gb.HeartDX, Y: gb.HeartY0, W: gb.HeartW, H: gb.HeartH}
	info.HeartPx = countHSVWrapPixels(img, heartROI, gb.HeartHSV)
	if info.HeartPx >= gb.HeartHSV.MinPixels {
		info.Preference = PrefLiked
	}
	info.GoldPx, info.PurplePx, info.BarMaxV = inspectRarityBar(img, rarityROI, gb.GoldHSV, gb.PurpleHSV)
	switch {
	case info.GoldPx >= gb.GoldHSV.MinPixels:
		info.Rarity = RarityHigh
	case info.PurplePx >= gb.PurpleHSV.MinPixels || int(info.BarMaxV) >= gb.ActiveBarMaxVMin:
		info.Rarity = RarityLow
	case int(info.BarMaxV) <= gb.DimmedBarMaxVMax && info.HeartPx < gb.HeartHSV.MinPixels:
		info.Preference = PrefDisliked
	}
	return info
}

// ScanGiftBar 按左对齐顺序扫描持有礼物槽位（上限 max_visible_slots），连续空槽达到阈值即停止。
func ScanGiftBar(img *image.RGBA, lay Layout) []GiftSlotInfo {
	gb := lay.GiftBar
	var out []GiftSlotInfo
	emptyStreak := 0
	for i := range max(gb.MaxVisibleSlots, 1) {
		slot := InspectGiftSlot(img, i, lay)
		if slot.Empty {
			emptyStreak++
			if emptyStreak >= max(gb.EmptyStopStreak, 1) {
				break
			}
			continue
		}
		emptyStreak = 0
		out = append(out, slot)
	}
	return out
}

// SelectGiftCandidates 过滤忌口礼物并按用户配置的 tier 策略（偏好喜爱 / 仅低稀有 / 仅高稀有）排序。
func SelectGiftCandidates(slots []GiftSlotInfo, tier string) []GiftSlotInfo {
	norm := strings.ToLower(strings.TrimSpace(tier))
	var liked, neutral []GiftSlotInfo
	for _, s := range slots {
		if s.Empty || s.Preference == PrefDisliked {
			continue
		}
		if norm == "low_only" && s.Rarity != RarityLow {
			continue
		}
		if norm == "high_only" && s.Rarity != RarityHigh {
			continue
		}
		if s.Preference == PrefLiked {
			liked = append(liked, s)
		} else {
			neutral = append(neutral, s)
		}
	}
	return append(liked, neutral...)
}

// IdentifySelectedCharacter 通过名称 OCR 与顶部头像环 AvatarMatcher 识别「同谋」当前选中角色。
func IdentifySelectedCharacter(eng *vision.Engine, img *image.RGBA, lay Layout, roster CharacterRoster, matcher *vision.AvatarMatcher) string {
	if eng != nil && img != nil {
		for _, key := range []string{"char_name_large", "char_name_header"} {
			roi := contract.RectFromArray(lay.ROIs[key])
			if txt, err := eng.OCRText(img, roi, contract.AnchorLeft, false); err == nil {
				if id, ok := roster.ResolveName(txt); ok {
					return id
				}
			}
		}
	}
	if matcher != nil && img != nil {
		if cx, ok := detectSelectedStripCX(img, lay.TopStrip); ok {
			if m := matcher.MatchCircle(img, cx, lay.TopStrip.CY, lay.TopStrip.Radius); m.Hit {
				return m.CharID
			}
		}
		// 红点通知/金色选中光环可能干扰选中定位：回退为扫描整条顶部头像栏，取 AvatarMatcher 最佳命中。
		best := vision.AvatarMatch{Score: -1}
		for _, cx := range lay.TopStrip.CXList {
			if m := matcher.MatchCircle(img, cx, lay.TopStrip.CY, lay.TopStrip.Radius); m.Hit && m.Score > best.Score {
				best = m
			}
		}
		if best.Hit {
			return best.CharID
		}
	}
	return ""
}

func IsAnyLikedTarget(raw string) bool {
	norm := strings.ToLower(strings.TrimSpace(raw))
	return norm == "" || norm == "any_liked" || norm == "auto" || norm == "auto_first"
}

func decodeRunAttach(sess *platform.Session, paramJSON string) RunParams {
	p := DefaultParams()
	if sess != nil {
		if rawNode, err := sess.GetNodeJSON("GiftAccomplices_Run"); err == nil && rawNode != "" {
			var wrapper struct {
				Attach json.RawMessage `json:"attach"`
			}
			if json.Unmarshal([]byte(rawNode), &wrapper) == nil && len(wrapper.Attach) > 0 {
				_ = json.Unmarshal(wrapper.Attach, &p)
			}
		}
	}
	if paramJSON != "" {
		_ = json.Unmarshal([]byte(paramJSON), &p)
	}
	return p
}

// InspectSlotRecognition 实现 GiftAccomplices_InspectSlot CustomRecognition 原语：
// 扫描底部礼物栏，排除忌口礼物并返回 1280×720 坐标空间中优先级最高的可选礼物槽位框。
type InspectSlotRecognition struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	mu    sync.Mutex
	plan  []GiftSlotInfo
}

func NewInspectSlotRecognition(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream) *InspectSlotRecognition {
	return &InspectSlotRecognition{cfg: cfg, paths: paths, diag: diag}
}

var _ maa.CustomRecognitionRunner = (*InspectSlotRecognition)(nil)

func (r *InspectSlotRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	sess, err := platform.NewSession(ctx, r.cfg, r.paths, r.diag)
	if err != nil {
		return nil, false
	}
	lay, err := LoadLayout(r.paths.DataPath())
	if err != nil {
		return nil, false
	}
	paramJSON := ""
	if arg != nil {
		paramJSON = arg.CustomRecognitionParam
	}
	p := decodeRunAttach(sess, paramJSON)
	var step struct {
		Ordinal int `json:"ordinal"`
	}
	if json.Unmarshal([]byte(paramJSON), &step) != nil || step.Ordinal < 1 || step.Ordinal > 3 {
		return nil, false
	}
	img, err := rgbaFromRecoArg(sess, arg)
	if err != nil || img == nil {
		return nil, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if step.Ordinal == 1 {
		eng := vision.NewEngine(sess, sess.Locale())
		capacityText, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["recipient_capacity"]), contract.AnchorRight, false)
		capacity := giftCapacity(capacityText)
		r.plan = nil
		if capacity > 0 {
			cands := SelectGiftCandidates(ScanGiftBar(img, lay), p.Tier)
			stock := make(map[int]int, len(cands))
			available := 0
			for _, slot := range cands {
				// The inventory count is at the lower right of each gift tile.
				roi := contract.Rect{X: slot.Center[0] + 10, Y: 601, W: 17, H: 18}
				text, _ := eng.OCRText(img, roi, contract.AnchorLeft, true)
				n, err := strconv.Atoi(strings.TrimSpace(text))
				if err == nil && n > 0 {
					stock[slot.Index] = n
					available += n
					if available >= min(max(p.Count, 1), 3, capacity) {
						break
					}
				}
			}
			r.plan = PlanGifts(cands, stock, min(max(p.Count, 1), 3, capacity))
		}
	}
	if step.Ordinal > len(r.plan) {
		r.diag.Emit("gifting", "inspect_slot_none", map[string]any{
			"tier": p.Tier, "ordinal": step.Ordinal, "planned": len(r.plan),
		})
		return nil, false
	}
	best := r.plan[step.Ordinal-1]
	box := maa.Rect{best.Center[0] - 3, best.Center[1] - 3, 6, 6}
	type slotDetail struct {
		Index      int            `json:"index"`
		Preference GiftPreference `json:"preference"`
		Rarity     GiftRarity     `json:"rarity"`
		Tier       string         `json:"tier"`
	}
	detail, err := json.Marshal(slotDetail{
		Index:      best.Index,
		Preference: best.Preference,
		Rarity:     best.Rarity,
		Tier:       p.Tier,
	})
	if err != nil {
		return nil, false
	}
	r.diag.Emit("gifting", "inspect_slot_hit", map[string]any{
		"index":   best.Index,
		"ordinal": step.Ordinal,
		"planned": len(r.plan),
		"pref":    best.Preference,
		"rare":    best.Rarity,
		"tier":    p.Tier,
	})
	return &maa.CustomRecognitionResult{Box: box, Detail: string(detail)}, true
}

// MatchCharRecognition 实现 GiftAccomplices_MatchCharacter CustomRecognition 原语：
// 判断「同谋」当前选中角色是否匹配目标（any_liked 立即锁定当前首位并进入 targetCommitted 态）。
type MatchCharRecognition struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
}

func NewMatchCharRecognition(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream) *MatchCharRecognition {
	return &MatchCharRecognition{cfg: cfg, paths: paths, diag: diag}
}

var _ maa.CustomRecognitionRunner = (*MatchCharRecognition)(nil)

// MatchTargetCharacter 校验当前选中角色是否命中目标策略（any_liked 短路或精确角色 ID 匹配）。
func MatchTargetCharacter(
	p RunParams,
	lay Layout,
	identify func() (cur string, roster CharacterRoster, ok bool),
) (box maa.Rect, detail string, matchedChar string, ok bool) {
	if !IsAnyLikedTarget(p.Target) {
		cur, roster, ready := identify()
		if !ready {
			return maa.Rect{}, "", "", false
		}
		wanted := strings.ToLower(strings.TrimSpace(p.Target))
		if id, resolved := roster.ResolveName(p.Target); resolved {
			wanted = id
		}
		if cur == "" || cur != wanted {
			return maa.Rect{}, "", "", false
		}
		matchedChar = cur
	}

	roi := lay.ROIs["gift_entry_btn"]
	if roi[2] <= 0 || roi[3] <= 0 {
		roi = [4]int{510, 155, 72, 65}
	}
	type matchDetail struct {
		Target          string `json:"target"`
		MatchedChar     string `json:"matched_char"`
		TargetCommitted bool   `json:"target_committed"`
	}
	raw, err := json.Marshal(matchDetail{
		Target:          p.Target,
		MatchedChar:     matchedChar,
		TargetCommitted: true,
	})
	if err != nil {
		return maa.Rect{}, "", "", false
	}
	return maa.Rect{roi[0], roi[1], roi[2], roi[3]}, string(raw), matchedChar, true
}

func (r *MatchCharRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	sess, err := platform.NewSession(ctx, r.cfg, r.paths, r.diag)
	if err != nil {
		return nil, false
	}
	lay, err := LoadLayout(r.paths.DataPath())
	if err != nil {
		return nil, false
	}
	paramJSON := ""
	if arg != nil {
		paramJSON = arg.CustomRecognitionParam
	}
	p := decodeRunAttach(sess, paramJSON)

	box, detail, cur, ok := MatchTargetCharacter(p, lay, func() (string, CharacterRoster, bool) {
		roster, _ := LoadCharacterRoster(r.paths.DataPath())
		img, capErr := rgbaFromRecoArg(sess, arg)
		if capErr != nil || img == nil {
			return "", roster, false
		}
		eng := vision.NewEngine(sess, sess.Paths().ActiveLocale())
		avatarsDir := filepath.Join(r.paths.ResourceRoot(), "base", "image", "avatars")
		matcher, _ := vision.LoadAvatarMatcher(avatarsDir)
		return IdentifySelectedCharacter(eng, img, lay, roster, matcher), roster, true
	})
	if !ok {
		return nil, false
	}
	r.diag.Emit("gifting", "target_committed", map[string]any{
		"target":       p.Target,
		"matched_char": cur,
	})
	return &maa.CustomRecognitionResult{
		Box:    box,
		Detail: detail,
	}, true
}

func rgbaFromRecoArg(sess *platform.Session, arg *maa.CustomRecognitionArg) (*image.RGBA, error) {
	if arg != nil && arg.Img != nil {
		return vision.ToRGBA(arg.Img), nil
	}
	return sess.Capture()
}

func countHSVWrapPixels(img *image.RGBA, roi contract.Rect, spec HSVWrapRange) int {
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.X+roi.W, b.Dx()), min(roi.Y+roi.H, b.Dy())
	cnt := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(x, y)
			h, s, v := vision.RGBToHSV(c.R, c.G, c.B)
			if (int(h) <= spec.HLowMax || int(h) >= spec.HHighMin) && int(s) >= spec.SMin && int(v) >= spec.VMin {
				cnt++
			}
		}
	}
	return cnt
}

func inspectRarityBar(img *image.RGBA, roi contract.Rect, gold, purple HSVRange) (int, int, uint8) {
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.X+roi.W, b.Dx()), min(roi.Y+roi.H, b.Dy())
	goldPx, purplePx := 0, 0
	var maxV uint8
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(x, y)
			h, s, v := vision.RGBToHSV(c.R, c.G, c.B)
			if v > maxV {
				maxV = v
			}
			if int(h) >= gold.HMin && int(h) <= gold.HMax && int(s) >= gold.SMin && int(v) >= gold.VMin {
				goldPx++
			}
			if int(h) >= purple.HMin && int(h) <= purple.HMax && int(s) >= purple.SMin && int(v) >= purple.VMin {
				purplePx++
			}
		}
	}
	return goldPx, purplePx, maxV
}

func meanStripMaxRGB(img *image.RGBA, roi contract.Rect) float64 {
	b := img.Bounds()
	x0, y0 := max(roi.X, 0), max(roi.Y, 0)
	x1, y1 := min(roi.X+roi.W, b.Dx()), min(roi.Y+roi.H, b.Dy())
	if x1 <= x0 || y1 <= y0 {
		return 0
	}
	var sum int
	var cnt int
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(x, y)
			sum += int(max(c.R, max(c.G, c.B)))
			cnt++
		}
	}
	if cnt == 0 {
		return 0
	}
	return float64(sum) / float64(cnt)
}

func detectSelectedStripCX(img *image.RGBA, strip TopStripSpec) (int, bool) {
	b := img.Bounds()
	bestCX, bestPx := 0, 0
	rInSq := strip.Radius * strip.Radius
	rOutSq := strip.HaloRadius * strip.HaloRadius
	g := strip.GoldHaloHSV
	for _, cx := range strip.CXList {
		px := 0
		for y := max(strip.CY-strip.HaloRadius, 0); y <= min(strip.CY+strip.HaloRadius, b.Dy()-1); y++ {
			dy := y - strip.CY
			for x := max(cx-strip.HaloRadius, 0); x <= min(cx+strip.HaloRadius, b.Dx()-1); x++ {
				dx := x - cx
				d2 := dx*dx + dy*dy
				if d2 < rInSq || d2 > rOutSq {
					continue
				}
				c := img.RGBAAt(x, y)
				h, s, v := vision.RGBToHSV(c.R, c.G, c.B)
				if int(h) >= g.HMin && int(h) <= g.HMax && int(s) >= g.SMin && int(v) >= g.VMin {
					px++
				}
			}
		}
		if px > bestPx {
			bestPx = px
			bestCX = cx
		}
	}
	return bestCX, bestPx >= g.MinPixels
}
