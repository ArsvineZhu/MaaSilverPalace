package tradeport

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/ariadne"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type fakeTradeDriver struct {
	img        *image.RGBA
	balance    string
	cardName   string
	modalPrice string
	modalStock string
	paidText   string
	modalOpen  bool
	bought     int
	clicks     [][2]int
	gotos      []ariadne.StateURI
}

func (d *fakeTradeDriver) Capture() (*image.RGBA, error) { return d.img, nil }
func (d *fakeTradeDriver) Stopping() bool                { return false }
func (d *fakeTradeDriver) Sleep(time.Duration) error     { return nil }
func (d *fakeTradeDriver) Goto(u ariadne.StateURI) error {
	d.gotos = append(d.gotos, u)
	return nil
}
func (d *fakeTradeDriver) TapKey(int) error { return nil }
func (d *fakeTradeDriver) ClickRef(x, y int, _ contract.AnchorMode, _ bool) error {
	d.clicks = append(d.clicks, [2]int{x, y})
	switch {
	case x == 95 && y == 218:
		d.modalOpen = true
	case x == 754 && y == 508:
		d.bought++
		d.modalOpen = false
	case x == 524 && y == 508:
		d.modalOpen = false
	}
	return nil
}
func (d *fakeTradeDriver) OCR(_ *image.RGBA, roi contract.Rect, _ contract.AnchorMode) ([]vision.OCRLine, error) {
	switch {
	case roi.X == 40 && roi.Y == 15 && roi.W == 220:
		if d.paidText != "" {
			return []vision.OCRLine{{Text: d.paidText, Box: roi}}, nil
		}
		return []vision.OCRLine{{Text: "银河商港", Box: roi}}, nil
	case roi.X == 1045 && roi.Y == 22:
		return []vision.OCRLine{{Text: d.balance, Box: roi}}, nil
	case roi.X == 300 && roi.Y == 178 && d.modalOpen:
		return []vision.OCRLine{{Text: "道具详情", Box: roi}}, nil
	case roi.X == 545 && roi.Y == 212 && d.modalOpen:
		return []vision.OCRLine{{Text: d.cardName, Box: roi}}, nil
	case roi.X == 875 && roi.Y == 380 && d.modalOpen:
		return []vision.OCRLine{{Text: d.modalPrice, Box: roi}}, nil
	case roi.X == 535 && roi.Y == 455 && d.modalOpen:
		return []vision.OCRLine{{Text: d.modalStock, Box: roi}}, nil
	case roi.X == 33 && roi.Y == 140:
		if d.bought == 0 {
			return []vision.OCRLine{{Text: d.cardName, Box: roi}}, nil
		}
	}
	return nil, nil
}

func TestTradePort_EnforcesSilverReserveAndAbortsOnPaidModal(t *testing.T) {
	lay, err := LoadLayout(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))

	// 1. Happy path: 512,376 Silver - 4,000 cost >= 100,000 reserve -> buys 1 whitelisted item.
	drvOK := &fakeTradeDriver{
		img: img, balance: "512,376", cardName: "反应釜晶体", modalPrice: "4000", modalStock: "限购:10/10",
	}
	p := DefaultParams(lay)
	p.Items = []string{"reactor_crystals"}
	res, err := Execute(drvOK, lay, p)
	if err != nil || !res.Succeeded || res.Purchased != 1 || res.SilverSpent != 4000 {
		t.Fatalf("expected 1 purchase costing 4000, got %+v err=%v", res, err)
	}

	// 2. Reserve guard: 102,000 Silver - 4,000 cost < 100,000 reserve -> cancels modal, 0 buys.
	drvLow := &fakeTradeDriver{
		img: img, balance: "102,000", cardName: "反应釜晶体", modalPrice: "4000", modalStock: "限购:10/10",
	}
	resLow, err := Execute(drvLow, lay, p)
	if err != nil || !resLow.Succeeded || resLow.Purchased != 0 || resLow.SkippedReserve == 0 {
		t.Fatalf("expected reserve guard skip, got %+v err=%v", resLow, err)
	}

	// 3. Hard paid-currency redline: seeing 商城/¥/哲石 aborts with ErrSafetyRedlineBlocked.
	drvPaid := &fakeTradeDriver{img: img, balance: "512,376", paidText: "商城 特惠礼包 ¥98"}
	_, err = Execute(drvPaid, lay, p)
	if !contract.IsRedline(err) {
		t.Fatalf("expected SAFETY_REDLINE_BLOCKED on paid shop prompt, got %v", err)
	}
}
