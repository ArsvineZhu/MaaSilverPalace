package scarletgambit

import (
	"cmp"
	"math/rand/v2"
	"slices"
)

type ActionKind string

const (
	ActionPlay    ActionKind = "play"
	ActionDiscard ActionKind = "discard"
)

type TurnDecision struct {
	Kind      ActionKind     `json:"kind"`
	Indices   []int          `json:"indices"`
	Breakdown ScoreBreakdown `json:"breakdown"`
	Expected  float64        `json:"expected_value"`
	Reason    string         `json:"reason"`
}

// ChooseBestTurnAction evaluates all play subsets and CRN Monte Carlo discard candidates
// to decide whether to play immediately or dig for higher EV / lethal.
func ChooseBestTurnAction(hand []Card, rc RunContext, cat *Catalog) TurnDecision {
	if len(hand) == 0 {
		return TurnDecision{Kind: ActionPlay}
	}
	orderedRC := rc
	orderedRC.Informants = RecommendInformantOrder(rc.Informants, cat)

	subsets := enumeratePlaySubsets(hand)
	needed := orderedRC.RemainingNeeded()
	playsLeft := max(orderedRC.PlaysLeft, 1)
	paceTarget := float64(needed) / float64(playsLeft)

	var bestLethal *TurnDecision
	var bestPlay TurnDecision
	bestPlayEff := -1.0

	for _, idxs := range subsets {
		bd := EvaluatePlay(hand, idxs, orderedRC, cat)
		isLethal := needed == 0 || bd.TotalScore >= needed
		if isLethal {
			cand := TurnDecision{Kind: ActionPlay, Indices: idxs, Breakdown: bd, Expected: float64(bd.TotalScore), Reason: "lethal"}
			if bestLethal == nil ||
				bd.ScalingDelta > bestLethal.Breakdown.ScalingDelta ||
				(bd.ScalingDelta == bestLethal.Breakdown.ScalingDelta && bd.TotalScore > bestLethal.Breakdown.TotalScore) {
				cp := cand
				bestLethal = &cp
			}
		}
		scaleMult := 4.0
		if float64(bd.TotalScore) >= paceTarget*0.7 {
			scaleMult = 15.0
		}
		eff := float64(bd.TotalScore) + bd.ScalingDelta*scaleMult
		if eff > bestPlayEff {
			bestPlayEff = eff
			bestPlay = TurnDecision{Kind: ActionPlay, Indices: idxs, Breakdown: bd, Expected: eff, Reason: "best_play"}
		}
	}

	if bestLethal != nil {
		return *bestLethal
	}

	// If discards remain, evaluate discard candidates with deterministic Common Random Numbers (CRN).
	if orderedRC.DiscardsLeft > 0 && playsLeft > 0 {
		deck := orderedRC.RemainingDeck
		if len(deck) == 0 {
			deck = remainingDeckEstimate(hand, orderedRC.CharacterID)
		}
		if len(deck) > 0 {
			discCands := generateDiscardCandidates(hand, bestPlay.Indices)
			seed := uint64(max(orderedRC.RoundNum, 1)*1009 + max(orderedRC.TargetScore, 1)*37 + orderedRC.DiscardsLeft*13 + len(deck)*7)
			nSamples := 36
			if len(hand) >= 9 {
				nSamples = 20
			}
			pen := discardOpportunityPenalty(orderedRC)
			playVal := max(float64(bestPlay.Breakdown.TotalScore), 1.0)

			var bestDisc *TurnDecision
			bestDiscUtil := -1.0

			for _, dIdxs := range discCands {
				if len(dIdxs) == 0 {
					continue
				}
				evScore, pLethal, evScale := simulateDiscardCRN(hand, dIdxs, deck, orderedRC, cat, seed, nSamples)
				finalRound := orderedRC.TotalRounds > 0 && orderedRC.RoundNum >= orderedRC.TotalRounds
				scaleTerm := evScale * 10.0
				if finalRound {
					scaleTerm = 0
				}
				util := pLethal*float64(max(needed, 100))*1.25 + evScore + scaleTerm
				shouldDiscard := false
				reason := ""

				switch {
				case orderedRC.CharacterID == "04_bentham":
					if pLethal >= 0.45 && evScore >= 1.30*playVal {
						shouldDiscard, reason = true, "bentham_high_lethal_dig"
					}
				case pen == 0 && (pLethal >= 0.12 || evScore >= 1.05*playVal):
					shouldDiscard, reason = true, "free_core_upgrade"
				case pLethal >= 0.25+0.4*pen && evScore >= (1.05+pen)*playVal:
					if !(bestPlay.Breakdown.ScalingDelta > 0 && playVal >= 0.55*float64(needed) && pLethal < 0.40) {
						shouldDiscard, reason = true, "lethal_dig"
					}
				case evScore >= (1.22+pen)*playVal:
					shouldDiscard, reason = true, "high_ev_dig"
				case playVal < paceTarget && evScore >= (1.08+0.5*pen)*playVal:
					shouldDiscard, reason = true, "behind_pace_dig"
				}

				if shouldDiscard && util > bestDiscUtil {
					bestDiscUtil = util
					bestDisc = &TurnDecision{
						Kind:     ActionDiscard,
						Indices:  dIdxs,
						Expected: evScore,
						Reason:   reason,
					}
				}
			}
			if bestDisc != nil {
				return *bestDisc
			}
		}
	}

	// Pad non-lethal <5-card play with zero-downside junk kickers to cycle the deck for free.
	bestPlay.Indices = attachFreeJunkKickers(hand, bestPlay.Indices, bestPlay.Breakdown, orderedRC, cat)
	return bestPlay
}

func enumeratePlaySubsets(hand []Card) [][]int {
	n := len(hand)
	maxPick := min(n, 5)
	if n <= 8 {
		var out [][]int
		var cur []int
		var dfs func(start, k int)
		dfs = func(start, k int) {
			if len(cur) == k {
				out = append(out, slices.Clone(cur))
				return
			}
			for i := start; i <= n-(k-len(cur)); i++ {
				cur = append(cur, i)
				dfs(i+1, k)
				cur = cur[:len(cur)-1]
			}
		}
		for k := 1; k <= maxPick; k++ {
			dfs(0, k)
		}
		return out
	}

	// Smart canonical subset generator for Argos (n >= 9): singles, pairs/trips/quads, suit flushes, top-rank 5s.
	var out [][]int
	for i := range n {
		out = append(out, []int{i})
	}
	byRank := map[int][]int{}
	bySuit := map[Suit][]int{}
	order := make([]int, n)
	for i, c := range hand {
		byRank[c.Rank] = append(byRank[c.Rank], i)
		bySuit[c.Suit] = append(bySuit[c.Suit], i)
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int { return cmp.Compare(hand[b].Rank, hand[a].Rank) })
	if len(order) >= 5 {
		top5 := slices.Clone(order[:5])
		slices.Sort(top5)
		out = append(out, top5)
	}
	var pairs [][]int
	for _, grp := range byRank {
		for k := 2; k <= min(len(grp), 5); k++ {
			sub := slices.Clone(grp[:k])
			slices.Sort(sub)
			out = append(out, sub)
		}
		if len(grp) >= 2 {
			pairs = append(pairs, grp[:2])
		}
	}
	for i := 0; i < len(pairs); i++ {
		for j := i + 1; j < len(pairs); j++ {
			out = append(out, unionIndices(pairs[i], pairs[j]))
		}
	}
	for _, sGrp := range bySuit {
		if len(sGrp) >= 5 {
			slices.SortFunc(sGrp, func(a, b int) int { return cmp.Compare(hand[b].Rank, hand[a].Rank) })
			fl := slices.Clone(sGrp[:5])
			slices.Sort(fl)
			out = append(out, fl)
		}
	}
	return out
}

func generateDiscardCandidates(hand []Card, bestPlay []int) [][]int {
	n := len(hand)
	var cands [][]int
	keepToDiscard := func(keep map[int]bool) []int {
		var disc []int
		for i := range n {
			if !keep[i] {
				disc = append(disc, i)
			}
		}
		if len(disc) > 5 {
			slices.SortFunc(disc, func(a, b int) int { return cmp.Compare(hand[a].Rank, hand[b].Rank) })
			disc = disc[:5]
			slices.Sort(disc)
		}
		return disc
	}

	// 1. Discard everything outside bestPlay.
	playKeep := map[int]bool{}
	for _, idx := range bestPlay {
		playKeep[idx] = true
	}
	if d := keepToDiscard(playKeep); len(d) > 0 {
		cands = append(cands, d)
	}

	// 2. Keep 3-4 suited cards for flush draws.
	bySuit := map[Suit][]int{}
	for i, c := range hand {
		bySuit[c.Suit] = append(bySuit[c.Suit], i)
	}
	for _, idxs := range bySuit {
		if len(idxs) >= 3 && len(idxs) <= 4 {
			keep := map[int]bool{}
			for _, idx := range idxs {
				keep[idx] = true
			}
			if d := keepToDiscard(keep); len(d) > 0 {
				cands = append(cands, d)
			}
		}
	}

	// 3. Dump weakest 3, 4, 5 unenhanced cards.
	order := make([]int, n)
	for i := range n {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		va := hand[a].BaseChips()
		if hand[a].Insignia != "" || hand[a].Edition != "" {
			va += 30
		}
		vb := hand[b].BaseChips()
		if hand[b].Insignia != "" || hand[b].Edition != "" {
			vb += 30
		}
		return cmp.Compare(va, vb)
	})
	for _, k := range []int{3, 4, 5} {
		if n >= k {
			d := slices.Clone(order[:k])
			slices.Sort(d)
			cands = append(cands, d)
		}
	}
	return cands
}

func simulateDiscardCRN(hand []Card, discardIdxs []int, deck []Card, rc RunContext, cat *Catalog, seed uint64, samples int) (float64, float64, float64) {
	discSet := map[int]bool{}
	for _, idx := range discardIdxs {
		discSet[idx] = true
	}
	var kept []Card
	for i, c := range hand {
		if !discSet[i] {
			kept = append(kept, c)
		}
	}
	drawCnt := min(len(discardIdxs), len(deck))
	if drawCnt <= 0 {
		return 0, 0, 0
	}

	nextRC := rc
	nextRC.DiscardsLeft = max(rc.DiscardsLeft-1, 0)
	needed := nextRC.RemainingNeeded()

	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	perm := make([]int, len(deck))
	for i := range perm {
		perm[i] = i
	}

	var sumScore, sumScale float64
	var lethals int
	trialHand := make([]Card, len(kept)+drawCnt)

	for range samples {
		// Partial Fisher-Yates shuffle of drawCnt items.
		for i := range drawCnt {
			j := i + rng.IntN(len(perm)-i)
			perm[i], perm[j] = perm[j], perm[i]
		}
		copy(trialHand, kept)
		for i := range drawCnt {
			trialHand[len(kept)+i] = deck[perm[i]]
		}
		subs := enumeratePlaySubsets(trialHand)
		bestSc := 0
		bestScale := 0.0
		for _, sub := range subs {
			bd := EvaluatePlay(trialHand, sub, nextRC, cat)
			if bd.TotalScore > bestSc {
				bestSc = bd.TotalScore
				bestScale = bd.ScalingDelta
			}
		}
		sumScore += float64(bestSc)
		sumScale += bestScale
		if needed > 0 && bestSc >= needed {
			lethals++
		}
	}
	denom := float64(samples)
	return sumScore / denom, float64(lethals) / denom, sumScale / denom
}

func discardOpportunityPenalty(rc RunContext) float64 {
	pen := 0.0
	if rc.CharacterID == "04_bentham" {
		pen += 0.25
	}
	if rc.HasInformant("frugality") {
		pen += 0.08
	}
	if rc.HasInformant("desperation_crown") && rc.DiscardsLeft == 2 {
		pen += 0.22
	}
	if rc.HasInformant("asceticism") && rc.DiscardsLeft == 3 {
		pen += 0.28
	}
	return pen
}

func attachFreeJunkKickers(hand []Card, playIdxs []int, baseBD ScoreBreakdown, rc RunContext, cat *Catalog) []int {
	if len(playIdxs) >= 5 {
		return playIdxs
	}
	used := map[int]bool{}
	for _, idx := range playIdxs {
		used[idx] = true
	}
	var pool []int
	for i, c := range hand {
		if !used[i] && c.Insignia == "" && (c.Edition == "" || c.Edition == EditionNone) {
			pool = append(pool, i)
		}
	}
	slices.SortFunc(pool, func(a, b int) int { return cmp.Compare(hand[a].Rank, hand[b].Rank) })

	cur := slices.Clone(playIdxs)
	for _, cand := range pool {
		if len(cur) >= 5 {
			break
		}
		trial := append(slices.Clone(cur), cand)
		slices.Sort(trial)
		bd := EvaluatePlay(hand, trial, rc, cat)
		if bd.TotalScore >= baseBD.TotalScore && bd.ScalingDelta >= baseBD.ScalingDelta {
			cur = trial
			baseBD = bd
		}
	}
	return cur
}

func remainingDeckEstimate(hand []Card, characterID string) []Card {
	full := StandardDeck(characterID)
	used := make([]bool, len(full))
	for _, h := range hand {
		for i, d := range full {
			if !used[i] && d.Rank == h.Rank && d.Suit == h.Suit {
				used[i] = true
				break
			}
		}
	}
	var rem []Card
	for i, d := range full {
		if !used[i] {
			rem = append(rem, d)
		}
	}
	return rem
}

type ShopOffer struct {
	SlotIndex int    `json:"slot_index"`
	Kind      string `json:"kind"` // "informant" | "drink" | "wax_seal"
	ItemID    string `json:"item_id"`
	Price     int    `json:"price"`
	SoldOut   bool   `json:"sold_out"`
}

type ShopDecision struct {
	BuySlotIndex int     `json:"buy_slot_index"` // -1 if none
	Reroll       bool    `json:"reroll"`
	Score        float64 `json:"score"`
}

// PlanShopStep evaluates shop offers with interest-cap protection and character synergies.
func PlanShopStep(offers []ShopOffer, rerollCost, rerollsDone int, rc RunContext, cat *Catalog) ShopDecision {
	finalShop := rc.TotalRounds > 0 && rc.RoundNum >= rc.TotalRounds-1
	noInterest := rc.CharacterID == "04_bentham" || finalShop
	buyThreshold := 19.0
	if noInterest {
		buyThreshold = 14.0
	}

	maxInfs, maxSeals := 5, 2
	if ch, ok := cat.Characters[rc.CharacterID]; ok {
		maxInfs += ch.MaxInformantsDelta
		maxSeals += ch.MaxWaxSealsDelta
	}

	bestSlot, bestNet := -1, -1e9
	for _, off := range offers {
		net, ok := scoreShopOffer(off, maxInfs, maxSeals, noInterest, rc, cat)
		if ok && net >= buyThreshold && net > bestNet {
			bestNet = net
			bestSlot = off.SlotIndex
		}
	}
	if bestSlot >= 0 {
		return ShopDecision{BuySlotIndex: bestSlot, Score: bestNet}
	}
	return ShopDecision{
		BuySlotIndex: -1,
		Reroll:       shouldRerollShop(rerollCost, rerollsDone, noInterest, finalShop, rc),
	}
}

func scoreShopOffer(off ShopOffer, maxInfs, maxSeals int, noInterest bool, rc RunContext, cat *Catalog) (float64, bool) {
	if off.SoldOut || off.Price > rc.InsiderInfo || off.Price < 0 {
		return 0, false
	}
	var power, priceWeight float64
	switch off.Kind {
	case "informant":
		if len(rc.Informants) >= maxInfs || rc.HasInformant(off.ItemID) {
			return 0, false
		}
		priceWeight, power = 2.1, 50.0
		if spec, ok := cat.Informants[off.ItemID]; ok && spec.ShopBasePower > 0 {
			power = spec.ShopBasePower
		}
	case "drink":
		priceWeight, power = 2.6, 22.0
		if spec, ok := cat.Drinks[off.ItemID]; ok {
			if spec.ShopBasePower > 0 {
				power = spec.ShopBasePower
			}
			if rc.CharacterID == "06_gratia" && spec.TargetHandType == HandFlush {
				power += 22.0
			}
			if len(rc.Informants) == 0 && rc.InsiderInfo < 12 {
				power -= 10.0
			}
		}
	case "wax_seal":
		if len(rc.WaxSeals) >= maxSeals {
			return 0, false
		}
		priceWeight, power = 2.8, 24.0
		if spec, ok := cat.WaxSeals[off.ItemID]; ok {
			if spec.ShopBasePower > 0 {
				power = spec.ShopBasePower
			}
			if spec.EffectKind == "gain_insider_info" {
				power = max(power, 45.0)
			}
			if spec.EffectKind == "destroy_cards" && (rc.HasInformant("mole") || rc.HasInformant("assassin") || rc.HasInformant("bandit")) {
				power += 16.0
			}
		}
	default:
		return 0, false
	}

	interestPen := 0.0
	if !noInterest {
		beforeCap := min(rc.InsiderInfo/5, 5)
		after := rc.InsiderInfo - off.Price
		afterCap := min(after/5, 5)
		interestPen = float64(max(beforeCap-afterCap, 0)) * 6.5
		if rc.InsiderInfo >= 25 && after < 25 {
			interestPen += 3.0
		}
	}
	return power - float64(off.Price)*priceWeight - interestPen, true
}

func shouldRerollShop(rerollCost, rerollsDone int, noInterest, finalShop bool, rc RunContext) bool {
	afterReroll := rc.InsiderInfo - max(rerollCost, 0)
	switch {
	case noInterest && afterReroll >= 5 && rerollCost <= 6 && rerollsDone < 2:
		return true
	case afterReroll >= 25 && rerollCost <= 5 && rerollsDone < 2:
		return true
	case finalShop && afterReroll >= 4 && rerollsDone < 2:
		return true
	case len(rc.Informants) == 0 && rc.RoundNum >= 2 && afterReroll >= 5 && rerollsDone < 1:
		return true
	default:
		return false
	}
}
