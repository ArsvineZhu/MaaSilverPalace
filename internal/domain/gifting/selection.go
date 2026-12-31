package gifting

import (
	"strconv"
	"strings"
)

// giftCapacity reads the remaining daily allowance shown before the slash.
func giftCapacity(text string) int {
	left, _, ok := strings.Cut(text, "/")
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(left))
	if err != nil || n < 0 || n > 3 {
		return 0
	}
	return n
}

// PlanGifts distributes the allowance across eligible stacks in preference order.
func PlanGifts(candidates []GiftSlotInfo, stock map[int]int, count int) []GiftSlotInfo {
	var plan []GiftSlotInfo
	for _, slot := range candidates {
		for n := 0; n < stock[slot.Index] && len(plan) < count; n++ {
			plan = append(plan, slot)
		}
		if len(plan) >= count {
			break
		}
	}
	return plan
}
