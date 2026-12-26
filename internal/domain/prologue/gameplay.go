package prologue

import (
	"image"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type promptKind int

const (
	noPrompt promptKind = iota
	grapplePrompt
	interactionPrompt
)

func hasPaidTerms(text string) bool {
	if _, blocked := platform.DetectSafetyRedlineText(text, false); blocked {
		return true
	}
	_, hit := vision.ContainsAnyNormalized(text, []string{
		"购买", "充值", "补充精力", "精力不足", "补充空闲行程", "空闲行程补充",
		"解锁付费", "付费", "兑换", "商城", "Purchase", "Top Up", "Refill Stamina", "Refill Free Time", "Insufficient Stamina", "Insufficient Free Time", "Paid", "Buy", "Recharge", "Summon", "Recruit", "Gacha",
	})
	return hit
}

func classifyPrompt(text string, framed bool) promptKind {
	// OCR 只识别钩索专属文字及付费/抽卡禁词；普通交互不限制名称。
	if hasPaidTerms(text) {
		return noPrompt
	}
	if !framed {
		if _, hit := vision.ContainsAnyNormalized(text, []string{"钩索", "鉤索", "牵引索", "牽引索", "升跃装置", "升躍裝置", "Grappling Hook", "Ascent Device"}); hit {
			return grapplePrompt
		}
		return noPrompt
	}
	// 没有可读名称时不能排除付费、抽卡选项，保持不触发。
	if vision.NormalizeText(text) == "" {
		return noPrompt
	}
	return interactionPrompt
}

func (r *assist) interaction(img *image.RGBA, now time.Time) (time.Duration, error) {
	box, err := r.matchAt(img, r.tuning.InteractionKey, contract.AnchorCenter, false, "f_keycap", "f_grapple", "f_interact", "f_grapple_en", "f_ascent_en", "f_interact_en")
	if err != nil || box.Empty() {
		r.promptRepeated = noPrompt
		return milliseconds(r.tuning.IdlePollMS), err
	}
	labelROI := contract.Rect{
		X: box.Right(), Y: max(box.Y-r.tuning.InteractionLabelPad, 0),
		W: min(r.tuning.InteractionLabelWidth, img.Bounds().Dx()-box.Right()), H: box.H + 2*r.tuning.InteractionLabelPad,
	}
	label, err := r.ocr(img, labelROI)
	if err != nil {
		return milliseconds(r.tuning.IdlePollMS), err
	}
	world := r.layout.HUDROIs["world_wheel"]
	_, _, worldOK := r.eng.MatchKeywords(img, world.Rect(), contract.AnchorRight, world.Terms)
	if !worldOK {
		// 非中英轮盘名称也可通过两个独立的大世界 HUD 键帽判定。
		tab, e := r.matchAt(img, r.tuning.WorldTab, contract.AnchorRight, false, "world_tab")
		if e != nil || tab.Empty() {
			return milliseconds(r.tuning.IdlePollMS), e
		}
		alt, e := r.matchAt(img, r.tuning.WorldAlt, contract.AnchorRight, false, "world_alt")
		if e != nil || alt.Empty() {
			return milliseconds(r.tuning.IdlePollMS), e
		}
	}
	o := r.tuning.InteractionFrameOffset
	spec := templateSpec{ROI: [4]int{box.Right() + o[0], box.Center().Y + o[1], o[2], o[3]}, Threshold: r.tuning.InteractionFrameThreshold}
	frame, err := r.matchAt(img, spec, contract.AnchorCenter, false, "interaction_frame")
	if err != nil {
		return milliseconds(r.tuning.IdlePollMS), err
	}
	contextText, err := r.ocr(img, contract.RectFromArray(r.tuning.RefillModal))
	if err != nil || hasPaidTerms(contextText) {
		return milliseconds(r.tuning.IdlePollMS), err
	}
	kind := classifyPrompt(label, !frame.Empty())
	if kind == noPrompt || kind == grapplePrompt && !r.opts.Grapple ||
		kind == interactionPrompt && !r.opts.Interact {
		r.promptRepeated = noPrompt
		return milliseconds(r.tuning.IdlePollMS), nil
	}
	if kind == r.promptRepeated && nearby(box.Center(), r.promptBox.Center(), r.tuning.InteractionStability) && now.Before(r.nextPrompt) {
		return milliseconds(r.tuning.IdlePollMS), nil
	}
	r.promptRepeated, r.promptBox = kind, box
	r.nextPrompt = now.Add(milliseconds(r.tuning.InteractionRepeatMS))
	r.sess.Diag().Emit("prologue", "interaction", map[string]any{"kind": kind, "keycap": box, "frame": frame})
	// 仅在大世界 HUD 与对应提示同时存在时按 F，不处理后续购买或抽卡弹窗。
	return milliseconds(r.tuning.InteractionDelayMS), r.sess.ClickKey(r.layout.Keymap.Interact)
}

func (r *assist) combat(img *image.RGBA, now time.Time) (bool, time.Duration, error) {
	vp := r.sess.Viewport()
	// The first character's early-game HUD and the full-size skill HUD place E at different anchors.
	skill, err := r.match(img, "combat_e_icon", r.tuning.EarlySkillIcon, false)
	if err != nil {
		return false, 0, err
	}
	earlySkill := !skill.Empty()
	if !earlySkill {
		skill, err = r.match(img, "combat_e_icon", r.tuning.FullSkillIcon, false)
		if err != nil {
			return false, 0, err
		}
	}
	rd := r.radar.ReadMode(img, vp, false)
	_, hp := r.hud.ReadHPPercent(img, vp)
	if skill.Empty() && (!hp || !rd.HasEnemy) {
		r.alerts.Observe(img, false, now)
		return false, milliseconds(r.tuning.IdlePollMS), nil
	}
	reaction := r.qte.Detect(img)
	alert := r.alerts.Observe(img, hp, now)
	poll := time.Duration(r.layout.Timing.CombatPollS * float64(time.Second))
	if poll <= 0 {
		poll = milliseconds(r.tuning.IdlePollMS)
	}
	var action func() error
	switch reaction {
	case c3.QTEParry:
		action = func() error { return r.act.TapParry(r.sess) }
	case c3.QTEDodge:
		action = func() error { return r.act.TapDodge(r.sess) }
	case c3.QTEExecute:
		action = func() error { return r.act.TapExecute(r.sess) }
	case c3.QTEParryPreAlert, c3.QTEDodgePreAlert:
		// 与 C3 保持一致：预警帧不普攻，立即重采样确认。
		return true, min(poll, 10*time.Millisecond), nil
	case c3.QTENone:
	}
	if action == nil {
		switch alert.Action {
		case c3.AlertDodgeNow:
			action = func() error { return r.act.TapDodge(r.sess) }
		case c3.AlertParryNow:
			action = func() error { return r.act.TapParry(r.sess) }
		case c3.AlertArmedWait:
			return true, poll, nil
		case c3.AlertNone:
		}
	}
	if action == nil && rd.Cue == c3.RadarCueParryAlert && !now.Before(r.nextDodge) {
		r.nextDodge = now.Add(milliseconds(r.tuning.DodgeRepeatMS))
		action = func() error { return r.act.TapParry(r.sess) }
	}
	if action == nil && rd.Cue == c3.RadarCueAttackAlert && !now.Before(r.nextDodge) {
		r.nextDodge = now.Add(milliseconds(r.tuning.DodgeRepeatMS))
		action = func() error { return r.act.TapDodge(r.sess) }
	}
	wantsAttack := rd.HasEnemy || (earlySkill && hp)
	if action == nil && wantsAttack && !now.Before(r.nextAttack) {
		r.nextAttack = now.Add(milliseconds(r.tuning.AttackRepeatMS))
		action = func() error { return r.act.TapAttack(r.sess, r.sess.Config().C3.Combat.BurstClickHoldMs) }
	}
	if action != nil && !r.sess.Stopping() {
		return true, poll, r.act.WithKBMLease(r.sess, action)
	}
	return wantsAttack || reaction != c3.QTENone, poll, nil
}
