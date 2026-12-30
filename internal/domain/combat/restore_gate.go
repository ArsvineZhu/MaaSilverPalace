package combat

import (
	"image"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// And 子识别只复用识别算法与参数，不会应用节点级 inverse。
// 复位门控因此用 Custom 表达：大世界 HUD 在场，且战斗 HUD / 目标均不在场。
var (
	restoreWorldHUDROI    = [4]int{1120, 665, 155, 45}
	restoreCombatHUDROI   = [4]int{1120, 310, 155, 145}
	restoreObjectiveROI   = [4]int{20, 155, 220, 50}
	restoreWorldHUDTerms  = []string{"功能轮盘", "Function Wheel", "Wheel"}
	restoreCombatHUDTerms = []string{"简化模式", "化解", "锁定", "闪避", "Casual Mode", "Lock-On", "Parry", "Dodge"}
	restoreObjectiveTerms = []string{"击败所有敌人", "历练完成", "Defeat all enemies", "Gauntlet Complete"}
)

func RestoreGateHit(worldHUD, combatHUD, objective bool) bool {
	return worldHUD && !combatHUD && !objective
}

func worldReadyToRestore(eng *vision.Engine, img *image.RGBA) bool {
	if eng == nil || img == nil {
		return false
	}
	return RestoreGateHit(
		hasAnyTerm(eng, img, restoreWorldHUDROI, restoreWorldHUDTerms),
		hasAnyTerm(eng, img, restoreCombatHUDROI, restoreCombatHUDTerms),
		hasAnyTerm(eng, img, restoreObjectiveROI, restoreObjectiveTerms),
	)
}

// CanRestoreSettingsRecognition 实现 CombatStamina_CanRestoreSettings：
// 仅在已回到大世界、且不在战斗 HUD 时命中，避免副本内误开设置还原。
type CanRestoreSettingsRecognition struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
}

func NewCanRestoreSettingsRecognition(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream) *CanRestoreSettingsRecognition {
	return &CanRestoreSettingsRecognition{cfg: cfg, paths: paths, diag: diag}
}

var _ maa.CustomRecognitionRunner = (*CanRestoreSettingsRecognition)(nil)

func (r *CanRestoreSettingsRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	sess, err := platform.NewSession(ctx, r.cfg, r.paths, r.diag)
	if err != nil {
		return nil, false
	}
	var img *image.RGBA
	if arg != nil && arg.Img != nil {
		img = vision.ToRGBA(arg.Img)
	} else if cImg, cErr := sess.Capture(); cErr == nil {
		img = cImg
	}
	if img == nil {
		return nil, false
	}
	eng := vision.NewEngine(sess, r.paths.ActiveLocale())
	if !worldReadyToRestore(eng, img) {
		return nil, false
	}
	return &maa.CustomRecognitionResult{
		Box:    maa.Rect{restoreWorldHUDROI[0], restoreWorldHUDROI[1], restoreWorldHUDROI[2], restoreWorldHUDROI[3]},
		Detail: "world_ready_to_restore",
	}, true
}

var escMenuROI = [4]int{980, 420, 130, 50}
var escMenuTerms = []string{"脱离卡死", "Unstuck"}

func detectEscMenu(eng *vision.Engine, img *image.RGBA) bool {
	return hasAnyTerm(eng, img, escMenuROI, escMenuTerms)
}
