package combat

import (
	"encoding/json"
	"image"
	"strconv"
	"strings"
	"sync"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// StaminaTracker 跨节点追踪本轮历练领奖后的预计剩余精力，用于胜利结算页（无右上角计数器）执行保留精力下限判断。
type StaminaTracker struct {
	mu               sync.Mutex
	hasPostClaimEst  bool
	postClaimStamina int
	updatedAt        time.Time
}

func NewStaminaTracker() *StaminaTracker {
	return &StaminaTracker{}
}

func (t *StaminaTracker) Reset() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.hasPostClaimEst = false
	t.postClaimStamina = 0
	t.updatedAt = time.Time{}
}

func (t *StaminaTracker) RecordPostClaim(remaining int) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.hasPostClaimEst = true
	t.postClaimStamina = max(remaining, 0)
	t.updatedAt = time.Now()
}

func (t *StaminaTracker) Estimate() (int, bool) {
	if t == nil {
		return 0, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.hasPostClaimEst || time.Since(t.updatedAt) > 60*time.Second {
		return 0, false
	}
	return t.postClaimStamina, true
}

// ParseStaminaCounter 解析右上角「当前/240」自然精力计数器。
func ParseStaminaCounter(raw string) (cur, capVal int, ok bool) {
	m := reStaminaSlash.FindStringSubmatch(strings.TrimSpace(raw))
	if len(m) < 2 {
		return 0, 0, false
	}
	parts := strings.Split(m[0], "/")
	if len(parts) != 2 {
		return 0, 0, false
	}
	c, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	mx, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || mx < 100 || mx > 500 || c < 0 || c > mx+500 {
		return 0, 0, false
	}
	return c, mx, true
}

// SingleRunMinStaminaCost 返回目标副本单次领奖最低精力消耗（常规本 30，重案回顾周本 60）。
func SingleRunMinStaminaCost(cat *Catalog, category, stageID string) int {
	if cat != nil {
		if stg, ok := cat.FindStage(category, stageID); ok && stg.StaminaCost > 0 {
			return stg.StaminaCost
		}
		if catSpec, ok := cat.FindCategory(category); ok && catSpec.DefaultStaminaCost > 0 {
			return catSpec.DefaultStaminaCost
		}
	}
	if strings.EqualFold(strings.TrimSpace(category), "major_case_review") {
		return 60
	}
	return 30
}

func isItemOnlyRefill(policy string) bool {
	return strings.EqualFold(strings.TrimSpace(policy), "item_only")
}

// ShouldSkipTrialEntry 判断进本前是否应直接跳过历练：
// 策略为 none 时，若当前精力扣除单次最低消耗后低于保留下限，直接跳过不传送进本；
// 即使选择了双倍领奖，只要满足单倍且不低于保留下限，仍允许进本并在领奖弹窗自动降回单倍。
func ShouldSkipTrialEntry(curStam, minCost, minReserve int, refillPolicy string) bool {
	if isItemOnlyRefill(refillPolicy) {
		return false
	}
	return curStam-max(minCost, 1) < max(minReserve, 0)
}

// ShouldClaimDoubleReward 判断领奖弹窗是否允许选择双倍（60 精力）：
// 重案回顾（单次 60）不存在双倍档位直接返回 false；常规本在策略为 item_only 或扣除双倍后仍满足保留下限时返回 true，否则自动降回单倍。
func ShouldClaimDoubleReward(curStam, minCost, minReserve int, refillPolicy string) bool {
	if minCost >= 60 {
		return false
	}
	if isItemOnlyRefill(refillPolicy) {
		return true
	}
	return curStam-max(minCost, 1)*2 >= max(minReserve, 0)
}

// ShouldStopRetryForReserve 判断胜利结算页是否应停止「再来一次」：
// 策略为 none 时，若估算剩余精力扣除下一次最低消耗后低于保留下限，立即退出历练。
func ShouldStopRetryForReserve(estRemaining, minCost, minReserve int, refillPolicy string) bool {
	if isItemOnlyRefill(refillPolicy) {
		return false
	}
	return estRemaining-max(minCost, 1) < max(minReserve, 0)
}

func decodeCombatNodeParams(sess *platform.Session, cfg config.Snapshot) RunParams {
	p := DefaultRunParams(cfg.Safety)
	if sess == nil {
		return p
	}
	if rawNode, err := sess.GetNodeJSON("SP_Arena_CombatNode"); err == nil && rawNode != "" {
		var wrapper struct {
			Attach json.RawMessage `json:"attach"`
		}
		if json.Unmarshal([]byte(rawNode), &wrapper) == nil && len(wrapper.Attach) > 0 {
			_ = json.Unmarshal(wrapper.Attach, &p)
		}
	}
	return p
}

// CheckBudgetRecognition 实现 SP_Stamina_CheckBudget CustomRecognition：
// 统一承担历练进本前精力预检、领奖弹窗双倍不足自动降单倍以及胜利结算页保留下限停刷判定。
type CheckBudgetRecognition struct {
	cfg     config.Snapshot
	paths   platform.Paths
	diag    *platform.DiagStream
	tracker *StaminaTracker
}

func NewCheckBudgetRecognition(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, tracker *StaminaTracker) *CheckBudgetRecognition {
	return &CheckBudgetRecognition{cfg: cfg, paths: paths, diag: diag, tracker: tracker}
}

var _ maa.CustomRecognitionRunner = (*CheckBudgetRecognition)(nil)

func (r *CheckBudgetRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	sess, err := platform.NewSession(ctx, r.cfg, r.paths, r.diag)
	if err != nil {
		return nil, false
	}
	var modeParam struct {
		Mode string `json:"mode"`
	}
	if arg != nil && arg.CustomRecognitionParam != "" {
		_ = json.Unmarshal([]byte(arg.CustomRecognitionParam), &modeParam)
	}
	p := decodeCombatNodeParams(sess, r.cfg)
	if p.DryRun {
		if modeParam.Mode == "record_1x_claim" {
			return &maa.CustomRecognitionResult{Box: maa.Rect{865, 307, 20, 20}, Detail: "dry_run_1x"}, true
		}
		return nil, false
	}

	cat, _ := LoadCatalog(r.paths.DataPath())
	minCost := SingleRunMinStaminaCost(cat, p.Category, p.StageID)

	var img *image.RGBA
	if arg != nil && arg.Img != nil {
		img = vision.ToRGBA(arg.Img)
	} else if cImg, cErr := sess.Capture(); cErr == nil {
		img = cImg
	}

	// 覆盖待办历练页 [1031..1140]、阶数选择页 [1055..1170] 与领奖弹窗 [1136..1241] 三处右上角精力计数。
	topRightROI := contract.Rect{X: 1000, Y: 20, W: 265, H: 38}
	readCur := func() (int, bool) {
		if img == nil {
			return 0, false
		}
		eng := vision.NewEngine(sess, r.paths.ActiveLocale())
		raw, oErr := eng.OCRText(img, topRightROI, contract.AnchorRight, false)
		if oErr != nil {
			return 0, false
		}
		cur, _, ok := ParseStaminaCounter(raw)
		return cur, ok
	}

	switch modeParam.Mode {
	case "skip_if_insufficient":
		r.tracker.Reset()
		cur, ok := readCur()
		if !ok {
			return nil, false
		}
		if ShouldSkipTrialEntry(cur, minCost, p.MinStaminaReserve, p.RefillPolicy) {
			r.diag.Emit("combat", "stamina_precheck_skip", map[string]any{
				"current":       cur,
				"min_cost":      minCost,
				"reserve":       p.MinStaminaReserve,
				"refill_policy": p.RefillPolicy,
				"category":      p.Category,
				"stage_id":      p.StageID,
			})
			return &maa.CustomRecognitionResult{Box: maa.Rect{1000, 20, 265, 38}, Detail: "stamina_insufficient_skip"}, true
		}
		return nil, false

	case "allow_2x_claim":
		cur, ok := readCur()
		if !ok {
			return &maa.CustomRecognitionResult{Box: maa.Rect{865, 397, 20, 20}, Detail: "2x_unreadable_default"}, true
		}
		if ShouldClaimDoubleReward(cur, minCost, p.MinStaminaReserve, p.RefillPolicy) {
			r.tracker.RecordPostClaim(cur - minCost*2)
			r.diag.Emit("combat", "stamina_claim_2x", map[string]any{
				"current":             cur,
				"double_cost":         minCost * 2,
				"reserve":             p.MinStaminaReserve,
				"estimated_remaining": max(cur-minCost*2, 0),
			})
			return &maa.CustomRecognitionResult{Box: maa.Rect{865, 397, 20, 20}, Detail: "2x_ok"}, true
		}
		r.diag.Emit("combat", "stamina_claim_downgrade_1x", map[string]any{
			"current":       cur,
			"double_cost":   minCost * 2,
			"single_cost":   minCost,
			"reserve":       p.MinStaminaReserve,
			"refill_policy": p.RefillPolicy,
		})
		return nil, false

	case "record_1x_claim":
		if cur, ok := readCur(); ok {
			r.tracker.RecordPostClaim(cur - minCost)
			r.diag.Emit("combat", "stamina_claim_1x", map[string]any{
				"current":             cur,
				"single_cost":         minCost,
				"reserve":             p.MinStaminaReserve,
				"estimated_remaining": max(cur-minCost, 0),
			})
		}
		return &maa.CustomRecognitionResult{Box: maa.Rect{865, 307, 20, 20}, Detail: "1x_ok"}, true

	case "stop_retry_if_reserve_reached":
		if isItemOnlyRefill(p.RefillPolicy) {
			return nil, false
		}
		est, ok := r.tracker.Estimate()
		if !ok {
			est, ok = readCur()
		}
		if ok && ShouldStopRetryForReserve(est, minCost, p.MinStaminaReserve, p.RefillPolicy) {
			r.diag.Emit("combat", "stamina_retry_reserve_stop", map[string]any{
				"estimated_remaining": est,
				"min_cost":            minCost,
				"reserve":             p.MinStaminaReserve,
				"refill_policy":       p.RefillPolicy,
			})
			return &maa.CustomRecognitionResult{Box: maa.Rect{360, 635, 220, 48}, Detail: "stamina_reserve_stop"}, true
		}
		return nil, false

	default:
		return nil, false
	}
}
