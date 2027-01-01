package hilbert

import (
	"image"
	"path/filepath"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// IsCardConfirmActive 检测选卡确认按钮 ROI 是否已点亮可用（平均亮度 >= 145），避免未选中时误点灰态按钮。
func IsCardConfirmActive(img *image.RGBA, lay Layout) bool {
	if img == nil {
		return false
	}
	xy, ok := lay.ClickPoints["card_confirm"]
	if !ok {
		return false
	}
	b := img.Bounds()
	x0, y0 := max(xy[0]-36, b.Min.X), max(xy[1]-14, b.Min.Y)
	x1, y1 := min(xy[0]+36, b.Max.X), min(xy[1]+14, b.Max.Y)
	if x1 <= x0 || y1 <= y0 {
		return false
	}
	var sumLuma, count int
	for y := y0; y < y1; y++ {
		off := (y - b.Min.Y) * img.Stride
		for x := x0; x < x1; x++ {
			p := off + (x-b.Min.X)*4
			luma := (299*int(img.Pix[p]) + 587*int(img.Pix[p+1]) + 114*int(img.Pix[p+2])) / 1000
			sumLuma += luma
			count++
		}
	}
	return count > 0 && sumLuma/count >= 145
}

func handleSmartCardPick(sess *platform.Session, bus *platform.InputBus, eng *vision.Engine, img *image.RGBA, lay Layout, p RunParams, carry CharacterSynergy, isCatalyst bool) {
	evals := EvaluateCards(eng, img, lay, carry, isCatalyst)
	best := BestCard(evals, p.PreferredCardIndex)
	if isCatalyst && p.UseCatalystRefresh && !best.IsUpgrade && best.Score < 36 {
		btnTxt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["refresh_btn"]), contract.AnchorRight, false)
		if _, visible := vision.ContainsAnyNormalized(btnTxt, lay.Keywords("refresh_btn")); visible {
			metaTxt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["refresh_meta"]), contract.AnchorRight, false)
			if cost, rem, ok := ParseRefreshInfo(metaTxt, btnTxt, lay.Keywords("refresh_btn")); ok {
				tkTxt, _ := eng.OCRText(img, contract.RectFromArray(lay.ROIs["modal_tickets"]), contract.AnchorRight, false)
				if ShouldRefreshCatalyst(best, ParseTickets(tkTxt), cost, rem) {
					refXY := lay.ClickPoints["card_refresh"]
					_ = bus.ClickRef(sess, refXY[0], refXY[1], contract.AnchorRight, false)
					_ = sess.SleepInterruptible(900 * time.Millisecond)
					return
				}
			}
		}
	}
	if len(lay.CardPositions) > 0 {
		idx := min(max(best.Index, 0), len(lay.CardPositions)-1)
		cardXY := lay.CardPositions[idx]
		_ = bus.ClickRef(sess, cardXY[0], cardXY[1], contract.AnchorCenter, false)
		_ = sess.SleepInterruptible(120 * time.Millisecond)
	}
	// 轮询确认按钮点亮状态（灰态 -> 亮态），替代固定盲等后二次点击。
	confirmActive := false
	titles := lay.Keywords("catalyst_pick")
	if !isCatalyst {
		titles = append(lay.Keywords("courtesy_pick"), lay.Keywords("souvenir_pick")...)
	}
	for range 5 {
		if fresh, err := sess.Capture(); err == nil && IsCardConfirmActive(fresh, lay) {
			// A bright background during the room transition can resemble
			// the confirm button. Verify the card screen before clicking.
			confirmActive = matchKW(eng, fresh, lay.ROIs["modal_title"], titles)
			break
		}
		_ = sess.SleepInterruptible(100 * time.Millisecond)
	}
	if confirmActive {
		confirmXY := lay.ClickPoints["card_confirm"]
		_ = bus.ClickRef(sess, confirmXY[0], confirmXY[1], contract.AnchorRight, false)
		_ = sess.SleepInterruptible(800 * time.Millisecond)
	}
}

func handleShopModal(sess *platform.Session, bus *platform.InputBus, eng *vision.Engine, lay Layout, carry CharacterSynergy) {
	buyXY := lay.ClickPoints["shop_buy"]
	// 购买全部经济实惠的礼宾卡（无槽位上限，直接提供被动增益）。
	for _, slot := range lay.ShopCourtesySlots {
		_ = bus.ClickRef(sess, slot[0], slot[1], contract.AnchorLeft, false)
		_ = sess.SleepInterruptible(350 * time.Millisecond)
		_ = bus.ClickRef(sess, buyXY[0], buyXY[1], contract.AnchorRight, false)
		_ = sess.SleepInterruptible(500 * time.Millisecond)
	}
	// 遍历催化剂货架，选购与主 C 属性或核心标签协同的高分催化剂。
	for _, slot := range lay.ShopCatalystSlots {
		_ = bus.ClickRef(sess, slot[0], slot[1], contract.AnchorLeft, false)
		_ = sess.SleepInterruptible(350 * time.Millisecond)
		curImg, err := sess.Capture()
		if err != nil {
			break
		}
		desc, _ := eng.OCRText(curImg, contract.RectFromArray(lay.ROIs["shop_desc"]), contract.AnchorRight, false)
		if ScoreCardText(0, desc, "blue", carry, true).Score >= 32 {
			_ = bus.ClickRef(sess, buyXY[0], buyXY[1], contract.AnchorRight, false)
			_ = sess.SleepInterruptible(500 * time.Millisecond)
		}
	}
	_ = bus.TapKey(sess, platform.VKEscape, 0)
	_ = sess.SleepInterruptible(700 * time.Millisecond)
}

// SelectCardAction 实现 RunHilbert_SelectCard CustomAction 原子动作：
// 负责催化剂 / 礼宾卡 / 纪念品协同评分选卡、[R] 刷新与补给商店选购。
type SelectCardAction struct {
	cfg     config.Snapshot
	paths   platform.Paths
	diag    *platform.DiagStream
	bus     *platform.InputBus
	tracker *RuntimeTracker
}

// NewSelectCardAction 创建旅馆选卡与补给商店选购动作。
func NewSelectCardAction(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream, bus *platform.InputBus, tracker *RuntimeTracker) *SelectCardAction {
	return &SelectCardAction{cfg: cfg, paths: paths, diag: diag, bus: bus, tracker: tracker}
}

var _ maa.CustomActionRunner = (*SelectCardAction)(nil)

func (a *SelectCardAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.cfg, a.paths, a.diag)
	if err != nil {
		return false
	}
	p := decodeRunAttach(sess, arg)
	if p.DryRun {
		return true
	}
	lay, err := LoadLayout(a.paths.DataPath())
	if err != nil {
		return false
	}
	img, err := sess.Capture()
	if err != nil {
		return false
	}
	eng := vision.NewEngine(sess, a.paths.ActiveLocale())
	syns := LoadCharacterSynergies(a.paths.DataPath())
	avatarMatcher, _ := vision.LoadAvatarMatcher(filepath.Join(a.paths.ResourceRoot(), "base", "image", "avatars"))
	_, carry := DetectCarrySynergy(img, avatarMatcher, syns, c3.ResolveLayout(sess))

	switch {
	case matchKW(eng, img, lay.ROIs["modal_title"], lay.Keywords("shop_screen")):
		a.tracker.ResetNav()
		handleShopModal(sess, a.bus, eng, lay, carry)
		a.tracker.RecordCurrentRoomClearedOnce("shop")
		return true
	case matchKW(eng, img, lay.ROIs["modal_title"], lay.Keywords("catalyst_pick")):
		a.tracker.ResetNav()
		// 入馆特权也会赠送催化剂，选卡本身不代表通关房间。
		handleSmartCardPick(sess, a.bus, eng, img, lay, p, carry, true)
		return true
	case matchKW(eng, img, lay.ROIs["modal_title"], lay.Keywords("courtesy_pick")) ||
		matchKW(eng, img, lay.ROIs["modal_title"], lay.Keywords("souvenir_pick")):
		a.tracker.ResetNav()
		handleSmartCardPick(sess, a.bus, eng, img, lay, p, carry, false)
		return true
	}
	// The pipeline recognized the card screen before this action captured
	// again. Let the room loop classify the current frame after a transition.
	a.diag.Emit("hilbert", "card_screen_changed", nil)
	return true
}
