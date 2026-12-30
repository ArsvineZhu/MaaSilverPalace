package combat

import (
	"image"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// detectArenaPause 同时识别暂停菜单中的「继续」和「退出战斗」，点击识别到的继续按钮恢复战斗。
func detectArenaPause(sess *platform.Session, eng *vision.Engine, frame *image.RGBA) (func() error, bool) {
	if sess == nil || eng == nil || frame == nil {
		return nil, false
	}
	lines, err := eng.OCR(frame, contract.Rect{X: 30, Y: 510, W: 280, H: 175}, contract.AnchorLeft, false)
	if err != nil {
		return nil, false
	}
	var resume *vision.OCRLine
	hasExit := false
	for i := range lines {
		text := vision.NormalizeText(lines[i].Text)
		switch text {
		case "继续", "resume", "continue":
			resume = &lines[i]
		case "退出战斗", "exitbattle", "leavebattle":
			hasExit = true
		}
	}
	if resume == nil || !hasExit {
		return nil, false
	}
	center := resume.Box.Center()
	return func() error {
		return sess.ClickActual(center.X, center.Y, false)
	}, true
}

func isClaimRewardsModal(eng *vision.Engine, img *image.RGBA, arenaUI ArenaUISpec) bool {
	if !hasAnyTerm(eng, img, arenaUI.ROIs["settlement_actions"], arenaUI.Keywords("claim_rewards")) {
		return false
	}
	if hasAnyTerm(eng, img, arenaUI.ROIs["interact_prompt"], arenaUI.Keywords("reward_beacon_interact")) {
		return false
	}
	if txt, err := eng.OCRText(img, contract.RectFromArray(arenaUI.ROIs["reward_modal_stamina"]), contract.AnchorRight, false); err == nil {
		if _, _, hasModalStam := ParseStaminaCounter(txt); hasModalStam {
			return true
		}
	}
	return hasAnyTerm(eng, img, arenaUI.ROIs["settlement_actions"], arenaUI.Keywords("claim_exclude"))
}

func closeEscMenu(bus *platform.InputBus, sess *platform.Session) bool {
	if bus == nil || sess == nil {
		return false
	}
	if err := bus.TapKey(sess, 27, 80); err != nil {
		return false
	}
	_ = sess.SleepInterruptible(1400 * time.Millisecond)
	return true
}
