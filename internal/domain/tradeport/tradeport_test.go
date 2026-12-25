package tradeport

import (
	"path/filepath"
	"testing"
)

func TestTradePortParsingAndReserveBudget(t *testing.T) {
	lay, err := LoadLayout(filepath.Join("..", "..", "..", "data"))
	if err != nil {
		t.Fatal(err)
	}

	if v, ok := ParsePositiveInt("512,376"); !ok || v != 512376 {
		t.Fatalf("ParsePositiveInt(512,376) = %d, %v", v, ok)
	}
	if rem, ok := ParseStockRemaining("限购:18/20"); !ok || rem != 18 {
		t.Fatalf("ParseStockRemaining(限购:18/20) = %d, %v", rem, ok)
	}
	if rem, ok := ParseStockRemaining("限购:0/20"); !ok || rem != 0 {
		t.Fatalf("ParseStockRemaining(限购:0/20) = %d, %v", rem, ok)
	}

	if !CanAffordWithinReserve(512376, 4000, 100000) {
		t.Fatal("expected 512376 - 4000 >= 100000 to be affordable")
	}
	if CanAffordWithinReserve(102000, 4000, 100000) {
		t.Fatal("expected 102000 - 4000 < 100000 to be rejected by reserve guard")
	}
	if CanAffordWithinReserve(100000, 0, 0) {
		t.Fatal("expected zero cost to be rejected")
	}

	kws := CollectWhitelistKeywords(lay, []string{"reactor_crystals", "keys", "gifts"})
	if len(kws) == 0 {
		t.Fatal("expected non-empty whitelist keywords")
	}
	foundGift := false
	for _, kw := range kws {
		if kw == "永生花束" {
			foundGift = true
			break
		}
	}
	if !foundGift {
		t.Fatalf("expected live gift keyword 永生花束 in whitelist, got %v", kws)
	}
	if _, ok := lay.ROIs["silver_balance_modal"]; !ok {
		t.Fatal("expected silver_balance_modal ROI in tradeport layout")
	}
}
