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
		if disc, ok := evaluateBestDiscard(hand, bestPlay, orderedRC, cat, needed, playsLeft, paceTarget); ok {
			return disc
		}
	}

	// Pad non-lethal <5-card play with zero-downside junk kickers to cycle the deck for free.
	bestPlay.Indices = attachFreeJunkKickers(hand, bestPlay.Indices, bestPlay.Breakdown, orderedRC, cat)
	return bestPlay
}

func evaluateBestDiscard(hand []Card, bestPlay TurnDecision, orderedRC RunContext, cat *Catalog, needed, playsLeft int, paceTarget float64) (TurnDecision, bool) {
	deck := orderedRC.RemainingDeck
	if len(deck) == 0 {
		deck = remainingDeckEstimate(hand, orderedRC.CharacterID)
	}
	if len(deck) == 0 {
		return TurnDecision{}, false
	}
	discCands := generateDiscardCandidates(hand, bestPlay.Indices, orderedRC, cat)
	seed := uint64(max(orderedRC.RoundNum, 1)*1009 + max(orderedRC.TargetScore, 1)*37 + orderedRC.DiscardsLeft*13 + len(deck)*7)
	nSamples := 40
	if len(hand) >= 9 {
		nSamples = 24
	}
	pen := discardOpportunityPenalty(orderedRC)
	playVal := max(float64(bestPlay.Breakdown.TotalScore), 1.0)
	finalRound := orderedRC.TotalRounds > 0 && orderedRC.RoundNum >= orderedRC.TotalRounds
	desperate := playsLeft == 1 && float64(needed) > playVal

	var bestDisc TurnDecision
	hasBest := false
	bestDiscUtil := -1.0

	for _, dIdxs := range discCands {
		if len(dIdxs) == 0 {
			continue
		}
		evScore, pLethal, evScale := simulateDiscardCRN(hand, dIdxs, deck, orderedRC, cat, seed, nSamples)
		scaleTerm := evScale * 10.0
		if finalRound || desperate {
			scaleTerm = 0
		}
		util := pLethal*float64(max(needed, 100))*1.35 + evScore + scaleTerm
		reason, ok := qualifyDiscardDecision(orderedRC, bestPlay, playsLeft, needed, paceTarget, playVal, pen, evScore, pLethal, desperate)
		if ok && util > bestDiscUtil {
			bestDiscUtil = util
			bestDisc = TurnDecision{
				Kind:     ActionDiscard,
				Indices:  dIdxs,
				Expected: evScore,
				Reason:   reason,
			}
			hasBest = true
		}
	}
	return bestDisc, hasBest
}

func qualifyDiscardDecision(rc RunContext, bestPlay TurnDecision, playsLeft, needed int, paceTarget, playVal, pen, evScore, pLethal float64, desperate bool) (string, bool) {
	switch {
	case desperate && (pLethal > 0 || evScore >= 1.03*playVal):
		return "final_play_desperation_dig", true
	case rc.CharacterID == "04_bentham":
		if pLethal >= 0.45 && evScore >= 1.28*playVal {
			return "bentham_high_lethal_dig", true
		}
		return "", false
	case rc.HasInformant("double_dealer") && playsLeft >= 3 && pLethal >= 0.40 && evScore >= 1.08*playVal:
		return "double_dealer_one_shot_dig", true
	case pen == 0 && (pLethal >= 0.12 || evScore >= 1.05*playVal):
		return "free_core_upgrade", true
	case pLethal >= 0.25+0.4*pen && evScore >= (1.05+pen)*playVal:
		if bestPlay.Breakdown.ScalingDelta > 0 && playVal >= 0.55*float64(needed) && pLethal < 0.40 {
			return "", false
		}
		return "lethal_dig", true
	case evScore >= (1.20+pen)*playVal:
		return "high_ev_dig", true
	case playVal < paceTarget && evScore >= (1.06+0.5*pen)*playVal:
		return "behind_pace_dig", true
	default:
		return "", false
	}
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

	// Canonical subset generator for Argos / expanded hands (n >= 9):
	// singles, pairs/trips/quads, two-pair, full houses, straights, flushes, straight flushes, top-5.
	var out [][]int
	seen := map[[5]int]bool{}
	addSub := func(sub []int) {
		if len(sub) == 0 || len(sub) > 5 {
			return
		}
		cp := slices.Clone(sub)
		slices.Sort(cp)
		var key [5]int
		for i := range 5 {
			key[i] = -1
		}
		copy(key[:], cp)
		if !seen[key] {
			seen[key] = true
			out = append(out, cp)
		}
	}

	for i := range n {
		addSub([]int{i})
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
		addSub(order[:5])
	}
	var pairs, trips [][]int
	for _, grp := range byRank {
		for k := 2; k <= min(len(grp), 5); k++ {
			addSub(grp[:k])
		}
		if len(grp) >= 2 {
			pairs = append(pairs, grp[:2])
		}
		if len(grp) >= 3 {
			trips = append(trips, grp[:3])
		}
	}
	for i := 0; i < len(pairs); i++ {
		for j := i + 1; j < len(pairs); j++ {
			addSub(unionIndices(pairs[i], pairs[j]))
		}
	}
	for _, tr := range trips {
		trRank := hand[tr[0]].Rank
		for _, pr := range pairs {
			if hand[pr[0]].Rank != trRank {
				addSub(unionIndices(tr, pr))
			}
		}
	}
	// Straights (5-card windows, including A-2-3-4-5 wheel).
	rankBest := map[int]int{}
	for r, grp := range byRank {
		rankBest[r] = grp[0]
		if r == 14 {
			rankBest[1] = grp[0]
		}
	}
	for start := 1; start <= 10; start++ {
		var seq []int
		for r := start; r < start+5; r++ {
			if idx, ok := rankBest[r]; ok {
				seq = append(seq, idx)
			}
		}
		if len(seq) == 5 {
			addSub(seq)
		}
	}
	// Flushes and Straight Flushes.
	for _, sGrp := range bySuit {
		if len(sGrp) >= 4 {
			slices.SortFunc(sGrp, func(a, b int) int { return cmp.Compare(hand[b].Rank, hand[a].Rank) })
			if len(sGrp) >= 5 {
				addSub(sGrp[:5])
			} else {
				addSub(sGrp[:4])
			}
			sByRank := map[int]int{}
			for _, idx := range sGrp {
				sByRank[hand[idx].Rank] = idx
				if hand[idx].Rank == 14 {
					sByRank[1] = idx
				}
			}
			for start := 1; start <= 10; start++ {
				var sf []int
				for r := start; r < start+5; r++ {
					if idx, ok := sByRank[r]; ok {
						sf = append(sf, idx)
					}
				}
				if len(sf) == 5 {
					addSub(sf)
				}
			}
		}
	}
	return out
}

func generateDiscardCandidates(hand []Card, bestPlay []int, rc RunContext, cat *Catalog) [][]int {
	n := len(hand)
	var cands [][]int
	seen := map[[5]int]bool{}
	addCand := func(disc []int) {
		if len(disc) == 0 {
			return
		}
		cp := slices.Clone(disc)
		if len(cp) > 5 {
			slices.SortFunc(cp, func(a, b int) int { return cmp.Compare(hand[a].Rank, hand[b].Rank) })
			cp = cp[:5]
		}
		slices.Sort(cp)
		var key [5]int
		for i := range 5 {
			key[i] = -1
		}
		copy(key[:], cp)
		if !seen[key] {
			seen[key] = true
			cands = append(cands, cp)
		}
	}
	keepToDiscard := func(keep map[int]bool) {
		var disc []int
		for i := range n {
			if !keep[i] {
				disc = append(disc, i)
			}
		}
		addCand(disc)
	}

	playKeep := map[int]bool{}
	for _, idx := range bestPlay {
		playKeep[idx] = true
	}
	keepToDiscard(playKeep)

	addSuitDrawDiscards(hand, rc, keepToDiscard)
	addStraightDrawDiscards(hand, keepToDiscard)
	addRankGroupDiscards(hand, keepToDiscard)
	addSynergyKeepDiscards(hand, rc, cat, keepToDiscard)
	addWeakestDumpDiscards(hand, addCand)
	return cands
}

func addSuitDrawDiscards(hand []Card, rc RunContext, keepToDiscard func(map[int]bool)) {
	suitMerged := ActiveModifiers(rc).SuitMerge
	bySuit := map[Suit][]int{}
	for i, c := range hand {
		bucket := mergedSuitBucket(c.Suit, suitMerged)
		bySuit[bucket] = append(bySuit[bucket], i)
	}
	for _, idxs := range bySuit {
		if len(idxs) >= 3 && len(idxs) <= 4 {
			keep := map[int]bool{}
			for _, idx := range idxs {
				keep[idx] = true
			}
			keepToDiscard(keep)
		}
	}
}

func addStraightDrawDiscards(hand []Card, keepToDiscard func(map[int]bool)) {
	rankIdx := map[int]int{}
	for i, c := range hand {
		if c.Rank < 2 || c.Rank > 14 {
			continue
		}
		if _, exists := rankIdx[c.Rank]; !exists {
			rankIdx[c.Rank] = i
		}
		if c.Rank == 14 {
			if _, exists := rankIdx[1]; !exists {
				rankIdx[1] = i
			}
		}
	}
	for start := 1; start <= 10; start++ {
		var win []int
		for r := start; r < start+5; r++ {
			if idx, ok := rankIdx[r]; ok {
				win = append(win, idx)
			}
		}
		if len(win) == 4 {
			keep := map[int]bool{}
			for _, idx := range win {
				keep[idx] = true
			}
			keepToDiscard(keep)
		}
	}
}

func addRankGroupDiscards(hand []Card, keepToDiscard func(map[int]bool)) {
	byRank := map[int][]int{}
	for i, c := range hand {
		byRank[c.Rank] = append(byRank[c.Rank], i)
	}
	bestPairRank := -1
	for r, grp := range byRank {
		if len(grp) >= 3 {
			keep := map[int]bool{}
			for _, idx := range grp {
				keep[idx] = true
			}
			keepToDiscard(keep)
		} else if len(grp) == 2 && r > bestPairRank {
			bestPairRank = r
		}
	}
	if bestPairRank > 0 {
		keep := map[int]bool{}
		for _, idx := range byRank[bestPairRank] {
			keep[idx] = true
		}
		keepToDiscard(keep)
	}
}

func addSynergyKeepDiscards(hand []Card, rc RunContext, cat *Catalog, keepToDiscard func(map[int]bool)) {
	bp := analyzeBuildProfile(rc, cat)
	synKeep := map[int]bool{}
	for i, c := range hand {
		if c.Insignia != "" || (c.Edition != "" && c.Edition != EditionNone) {
			synKeep[i] = true
			continue
		}
		if (bp.tags["face_cards"] > 0 && c.IsFace()) ||
			(bp.tags["odd_ranks"] > 0 && rankMatchesToken(c.Rank, "odd", false)) ||
			(bp.tags["even_ranks"] > 0 && rankMatchesToken(c.Rank, "even", false)) {
			synKeep[i] = true
		}
	}
	if len(synKeep) >= 2 && len(synKeep) < len(hand) {
		keepToDiscard(synKeep)
	}
}

func addWeakestDumpDiscards(hand []Card, addCand func([]int)) {
	n := len(hand)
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
			addCand(order[:k])
		}
	}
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
