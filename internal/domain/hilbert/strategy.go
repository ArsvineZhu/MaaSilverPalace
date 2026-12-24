package hilbert

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

var (
	reSlashPair = regexp.MustCompile(`(\d{1,2})\s*/\s*(\d{1,2})`)
	reFirstInt  = regexp.MustCompile(`\d+`)
	reLvUpgrade = regexp.MustCompile(`(?i)lv\s*\d\s*[>→]\s*lv\s*\d`)
)

// CharacterSynergy holds main-carry metadata loaded from data/characters/profiles.json.
type CharacterSynergy struct {
	ID                 string
	ElementCN          string
	CarryPriority      int
	Role               string
	UltMechanic        c3.UltMechanic
	UltStanceDurationS float64
	UltFinisherDelayS  float64
	UltCooldownS       float64
}

var elementCNMap = map[string]string{
	"ignis":    "燃烧",
	"glacies":  "凝结",
	"fulmen":   "电激",
	"gravitas": "重力",
	"radiatio": "辐射",
	"alba":     "纯化",
	"ferrugo":  "腐化",
}

func LoadCharacterSynergies(dataDir string) map[string]CharacterSynergy {
	out := map[string]CharacterSynergy{}
	raw, err := os.ReadFile(filepath.Join(dataDir, "characters", "profiles.json"))
	if err != nil {
		return out
	}
	var doc struct {
		Characters []struct {
			ID     string `json:"id"`
			Combat struct {
				Element            string  `json:"element"`
				Role               string  `json:"role"`
				CarryPriority      int     `json:"carry_priority"`
				UltMechanic        string  `json:"ult_mechanic"`
				UltStanceDurationS float64 `json:"ult_stance_duration_s"`
				UltFinisherDelayS  float64 `json:"ult_finisher_delay_s"`
				UltCooldownS       float64 `json:"ult_cooldown_s"`
			} `json:"combat"`
		} `json:"characters"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return out
	}
	for _, ch := range doc.Characters {
		out[ch.ID] = CharacterSynergy{
			ID:                 ch.ID,
			ElementCN:          elementCNMap[ch.Combat.Element],
			CarryPriority:      ch.Combat.CarryPriority,
			Role:               ch.Combat.Role,
			UltMechanic:        c3.UltMechanic(ch.Combat.UltMechanic),
			UltStanceDurationS: ch.Combat.UltStanceDurationS,
			UltFinisherDelayS:  ch.Combat.UltFinisherDelayS,
			UltCooldownS:       ch.Combat.UltCooldownS,
		}
	}
	return out
}

func BuildSquadRolesFromSynergies(syns map[string]CharacterSynergy, matches [4]vision.AvatarMatch) []c3.SquadSlotRole {
	out := make([]c3.SquadSlotRole, 0, 4)
	for i, m := range matches {
		if !m.Hit || m.CharID == "" {
			continue
		}
		if s, ok := syns[m.CharID]; ok {
			out = append(out, c3.SquadSlotRole{
				Slot:               i + 1,
				CharacterID:        s.ID,
				Archetype:          s.Role,
				UltMechanic:        s.UltMechanic,
				UltStanceDurationS: s.UltStanceDurationS,
				UltFinisherDelayS:  s.UltFinisherDelayS,
				UltCooldownS:       s.UltCooldownS,
			})
		}
	}
	return out
}

func DetectCarrySynergy(img *image.RGBA, matcher *vision.AvatarMatcher, syns map[string]CharacterSynergy, lay c3.Layout) (int, CharacterSynergy) {
	if img == nil || matcher == nil {
		return 1, CharacterSynergy{ElementCN: "燃烧"}
	}
	matches := c3.ScanSquadWheel(img, matcher, lay)
	prios := make(map[string]int, len(syns))
	for id, s := range syns {
		prios[id] = s.CarryPriority
	}
	plan := c3.AnalyzeSquad(matches, prios)
	slot := max(plan.MainDPSSlot, 1)
	if plan.ActiveCharID != "" {
		if s, ok := syns[plan.ActiveCharID]; ok {
			return slot, s
		}
	}
	for _, m := range matches {
		if m.Hit {
			if s, ok := syns[m.CharID]; ok {
				return slot, s
			}
		}
	}
	return slot, CharacterSynergy{ElementCN: "燃烧"}
}

type CardEval struct {
	Index     int
	Score     int
	IsUpgrade bool
	Rarity    string
	Text      string
}

// EvaluateCards scores all 3 offered Catalyst / Courtesy / Souvenir cards using HSV rarity headers,
// upgrade chains (Lv1>Lv2 / Lv2>Lv3), carry element match, and build-tag synergy.
func EvaluateCards(eng *vision.Engine, img *image.RGBA, lay Layout, carry CharacterSynergy, isCatalyst bool) []CardEval {
	boxes := lay.CardBoxes
	if len(boxes) == 0 {
		for _, pt := range lay.CardPositions {
			boxes = append(boxes, [4]int{max(pt[0]-116, 0), 130, 232, 400})
		}
	}
	evals := make([]CardEval, 0, len(boxes))
	for i, box := range boxes {
		rarity := classifyCardHeaderRarity(img, box)
		txt := ""
		if eng != nil && img != nil {
			txt, _ = eng.OCRText(img, contract.RectFromArray(box), contract.AnchorCenter, false)
		}
		ev := scoreCardText(i, txt, rarity, carry, isCatalyst)
		evals = append(evals, ev)
	}
	return evals
}

func scoreCardText(idx int, txt, rarity string, carry CharacterSynergy, isCatalyst bool) CardEval {
	sc := 0
	switch rarity {
	case "gold":
		sc += 48
	case "purple":
		sc += 24
	default:
		sc += 8
	}
	norm := vision.NormalizeText(txt)
	isUp := reLvUpgrade.MatchString(txt) || strings.Contains(txt, "2/3") || strings.Contains(txt, "3/3")
	if isCatalyst && isUp {
		sc += 65
	}
	if carry.ElementCN != "" && strings.Contains(txt, carry.ElementCN) {
		sc += 28
	}
	for _, kw := range []struct {
		term string
		pts  int
	}{
		{"暴击", 26}, {"攻击力", 22}, {"降低目标", 22}, {"易伤", 20}, {"高频", 16},
		{"普攻", 14}, {"直伤", 12}, {"真伤", 14}, {"伤害加成", 16}, {"绝技", 12},
		{"奇袭", 10}, {"恢复", 8}, {"生存", 6}, {"招待券", 6},
	} {
		if strings.Contains(txt, kw.term) || strings.Contains(norm, kw.term) {
			sc += kw.pts
		}
	}
	return CardEval{Index: idx, Score: sc, IsUpgrade: isUp, Rarity: rarity, Text: txt}
}

func BestCard(evals []CardEval, fallbackIdx int) CardEval {
	if len(evals) == 0 {
		return CardEval{Index: fallbackIdx}
	}
	best := evals[0]
	for _, ev := range evals[1:] {
		if ev.Score > best.Score {
			best = ev
		}
	}
	return best
}

// classifyCardHeaderRarity inspects the top header band of a 1280x720 card box for Gold SSR / Purple SR / Blue R.
func classifyCardHeaderRarity(img *image.RGBA, box [4]int) string {
	if img == nil {
		return "blue"
	}
	b := img.Bounds()
	sx, sy := float64(b.Dx())/1280.0, float64(b.Dy())/720.0
	x0 := max(int(float64(box[0]+14)*sx), 0)
	x1 := min(int(float64(box[0]+box[2]-14)*sx), b.Dx())
	y0 := max(int(float64(box[1]+16)*sy), 0)
	y1 := min(int(float64(box[1]+148)*sy), b.Dy())
	var goldPx, purplePx int
	for y := y0; y < y1; y += 2 {
		off := y * img.Stride
		for x := x0; x < x1; x += 2 {
			p := off + x*4
			h, s, v := vision.RGBToHSV(img.Pix[p], img.Pix[p+1], img.Pix[p+2])
			if h >= 14 && h <= 34 && s >= 100 && v >= 150 {
				goldPx++
			} else if h >= 115 && h <= 155 && s >= 65 && v >= 95 {
				purplePx++
			}
		}
	}
	if goldPx >= 180 {
		return "gold"
	}
	if purplePx >= 180 {
		return "purple"
	}
	return "blue"
}

// ParseRefreshInfo parses the unlocked catalyst refresh header ("20 | 剩余次数: 2/2") and returns
// (cost, remaining, available).
func ParseRefreshInfo(metaText, btnText string, btnKeywords []string) (int, int, bool) {
	if _, ok := vision.ContainsAnyNormalized(btnText, btnKeywords); !ok {
		return 0, 0, false
	}
	m := reSlashPair.FindStringSubmatch(metaText)
	if len(m) != 3 {
		return 0, 0, false
	}
	rem, err := strconv.Atoi(m[1])
	if err != nil || rem <= 0 {
		return 0, 0, false
	}
	cost := 20
	if cm := reFirstInt.FindString(metaText); cm != "" {
		if v, cErr := strconv.Atoi(cm); cErr == nil && v > 0 && v <= 500 && v != rem {
			cost = v
		}
	}
	return cost, rem, true
}

func ShouldRefreshCatalyst(best CardEval, tickets, cost, rem int) bool {
	if rem <= 0 || best.IsUpgrade || best.Score >= 36 {
		return false
	}
	if tickets > 0 && tickets < cost {
		return false
	}
	return true
}

func ParseProgress(txt string) (int, int, bool) {
	m := reSlashPair.FindStringSubmatch(txt)
	if len(m) != 3 {
		return 0, 0, false
	}
	cur, e1 := strconv.Atoi(m[1])
	tot, e2 := strconv.Atoi(m[2])
	if e1 != nil || e2 != nil || cur <= 0 || tot <= 0 {
		return 0, 0, false
	}
	return cur, tot, true
}

func ParseTickets(txt string) int {
	m := reFirstInt.FindString(txt)
	if m == "" {
		return 0
	}
	v, _ := strconv.Atoi(m)
	return v
}

// DoorPriority returns priority rank (higher is preferred) for a Hilbert room door label.
func DoorPriority(label, strategy string) int {
	norm := vision.NormalizeText(label)
	switch {
	case strings.Contains(label, "首领") || strings.Contains(norm, "boss"):
		return 100
	case strings.Contains(label, "补给") || strings.Contains(label, "商店") || strings.Contains(norm, "shop"):
		if strategy == "combat_max" {
			return 55
		}
		return 85
	case strings.Contains(label, "随机事件") || strings.Contains(label, "事件") || strings.Contains(norm, "event"):
		if strategy == "combat_max" {
			return 50
		}
		return 80
	case strings.Contains(label, "休整") || strings.Contains(norm, "rest"):
		return 75
	case strings.Contains(label, "困难") || strings.Contains(norm, "hard"):
		if strategy == "fast_safe" {
			return 45
		}
		return 70
	case strings.Contains(label, "战斗") || strings.Contains(norm, "combat"):
		if strategy == "fast_safe" {
			return 65
		}
		return 60
	default:
		return 0
	}
}
