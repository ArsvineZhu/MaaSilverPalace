package scarletgambit

import (
	"cmp"
	"math"
	"math/rand/v2"
	"slices"
)

type evalPlay struct {
	indices []int
	bd      ScoreBreakdown
}

type rolloutAction struct {
	kind    ActionKind
	indices []int
	bd      ScoreBreakdown
	reason  string
}

type rolloutStats struct {
	wins       int
	savedPlays float64
	asceticism float64
	growth     float64
	totalScore float64
}

// chooseTurnActionES runs the full-round paired CRN multi-play rollout solver
// (adapted from MIT Gloaming02/silverpalace-auto es_play / planner / rollout / strategy).
func chooseTurnActionES(hand []Card, rc RunContext, cat *Catalog) TurnDecision {
	if len(hand) == 0 {
		return TurnDecision{Kind: ActionPlay}
	}
	// Evaluate strictly in ACTUAL informant order (never assume unperformed reorders).
	subsets := enumeratePlaySubsets(hand)
	choices := make([]evalPlay, 0, len(subsets))
	for _, idxs := range subsets {
		choices = append(choices, evalPlay{indices: idxs, bd: EvaluatePlay(hand, idxs, rc, cat)})
	}
	slices.SortFunc(choices, func(a, b evalPlay) int {
		if c := cmp.Compare(b.bd.TotalScore, a.bd.TotalScore); c != 0 {
			return c
		}
		return cmp.Compare(len(a.indices), len(b.indices))
	})

	needed := rc.RemainingNeeded()
	playsLeft := max(rc.PlaysLeft, 1)
	best := choices[0]

	// 1. Instant lethal: never trade a guaranteed round win for RNG, prefer scaling triggers.
	if needed == 0 || best.bd.TotalScore >= needed {
		win := pickBestLethal(choices, needed)
		return TurnDecision{
			Kind:      ActionPlay,
			Indices:   win.indices,
			Breakdown: win.bd,
			Expected:  float64(win.bd.TotalScore),
			Reason:    "lethal",
		}
	}

	// 2. Final play with no discards left: highest immediate score is the only objective.
	if playsLeft == 1 && rc.DiscardsLeft <= 0 {
		return TurnDecision{
			Kind:      ActionPlay,
			Indices:   best.indices,
			Breakdown: best.bd,
			Expected:  float64(best.bd.TotalScore),
			Reason:    "final_play_best",
		}
	}

	// 3. Check deterministic zero-discard two-play finish already sitting in hand.
	var twoFinish *evalPlay
	if playsLeft >= 2 {
		twoFinish = findTwoPlayFinish(hand, choices, rc, cat, needed)
		if twoFinish != nil && (rc.DiscardsLeft <= 0 || rc.CharacterID == "04_bentham" || rc.HasInformant("asceticism")) {
			return TurnDecision{
				Kind:      ActionPlay,
				Indices:   twoFinish.indices,
				Breakdown: twoFinish.bd,
				Expected:  float64(twoFinish.bd.TotalScore),
				Reason:    "two_play_finish",
			}
		}
	}

	deck := rc.RemainingDeck
	if len(deck) == 0 {
		deck = remainingDeckEstimate(hand, rc.CharacterID)
	}
	if len(deck) < 5 {
		pick := best
		if twoFinish != nil {
			pick = *twoFinish
		}
		return TurnDecision{
			Kind:      ActionPlay,
			Indices:   pick.indices,
			Breakdown: pick.bd,
			Expected:  float64(pick.bd.TotalScore),
			Reason:    "thin_deck_best_play",
		}
	}

	actions := buildRolloutCandidates(hand, choices, twoFinish, rc, cat)
	if len(actions) == 1 {
		a := actions[0]
		return TurnDecision{Kind: a.kind, Indices: a.indices, Breakdown: a.bd, Expected: float64(a.bd.TotalScore), Reason: a.reason}
	}

	nSamples := 64
	if len(hand) >= 9 {
		nSamples = 48
	}
	chosen := runPairedRoundRollout(hand, deck, actions, rc, cat, needed, nSamples)
	if chosen.kind == ActionPlay {
		chosen = keepHighTieBreak(hand, deck, chosen, choices)
	}
	return TurnDecision{
		Kind:      chosen.kind,
		Indices:   chosen.indices,
		Breakdown: chosen.bd,
		Expected:  float64(chosen.bd.TotalScore),
		Reason:    chosen.reason,
	}
}

func pickBestLethal(choices []evalPlay, needed int) evalPlay {
	best := choices[0]
	for _, c := range choices {
		if needed > 0 && c.bd.TotalScore < needed {
			break
		}
		if c.bd.ScalingDelta > best.bd.ScalingDelta ||
			(c.bd.ScalingDelta == best.bd.ScalingDelta && c.bd.TotalScore > best.bd.TotalScore) {
			best = c
		}
	}
	return best
}

func findTwoPlayFinish(hand []Card, choices []evalPlay, rc RunContext, cat *Catalog, needed int) *evalPlay {
	if len(choices) < 2 {
		return nil
	}
	limit := min(len(choices), 48)
	hasTwin := rc.HasInformant("twin_crown")
	hasSat := rc.HasInformant("saturated_set")
	hasLast := rc.HasInformant("last_stand")

	type cacheKey struct {
		pairGain bool
		fiveGain bool
	}
	followupCache := map[cacheKey][]evalPlay{}

	getFollowups := func(first evalPlay) []evalPlay {
		key := cacheKey{
			pairGain: hasTwin && isPairHandType(first.bd.HandType),
			fiveGain: hasSat && len(first.bd.ScoringIndices) == 5,
		}
		if cached, ok := followupCache[key]; ok {
			return cached
		}
		if !key.pairGain && !key.fiveGain && !hasLast {
			followupCache[key] = choices[:limit]
			return choices[:limit]
		}
		nextRC := cloneRCWithGrowth(rc, boolToInt(key.pairGain), boolToInt(key.fiveGain), rc.PlaysLeft == 2)
		out := make([]evalPlay, 0, limit)
		for _, c := range choices[:limit] {
			out = append(out, evalPlay{indices: c.indices, bd: EvaluatePlay(hand, c.indices, nextRC, cat)})
		}
		slices.SortFunc(out, func(a, b evalPlay) int { return cmp.Compare(b.bd.TotalScore, a.bd.TotalScore) })
		followupCache[key] = out
		return out
	}

	for _, first := range choices[:limit] {
		for _, second := range getFollowups(first) {
			if first.bd.TotalScore+second.bd.TotalScore < needed {
				break
			}
			if disjointInts(first.indices, second.indices) {
				cp := first
				return &cp
			}
		}
	}
	return nil
}

func buildRolloutCandidates(hand []Card, choices []evalPlay, twoFinish *evalPlay, rc RunContext, cat *Catalog) []rolloutAction {
	var actions []rolloutAction
	seen := map[[6]int]bool{}
	add := func(kind ActionKind, idxs []int, bd ScoreBreakdown, reason string) {
		if len(idxs) == 0 || len(idxs) > 5 {
			return
		}
		cp := slices.Clone(idxs)
		slices.Sort(cp)
		var key [6]int
		if kind == ActionDiscard {
			key[0] = 1
		}
		for i := range 5 {
			key[i+1] = -1
		}
		copy(key[1:], cp)
		if !seen[key] {
			seen[key] = true
			actions = append(actions, rolloutAction{kind: kind, indices: cp, bd: bd, reason: reason})
		}
	}

	best := choices[0]
	if twoFinish != nil {
		add(ActionPlay, twoFinish.indices, twoFinish.bd, "two_play_finish")
	}
	add(ActionPlay, best.indices, best.bd, "best_play")

	// Add distinct-leftover alternative plays (e.g. saving a flush/pair core or cycling extra kickers).
	if rc.PlaysLeft > 1 {
		floorScore := int(float64(best.bd.TotalScore) * 0.55)
		leftSeen := map[[12]int]bool{}
		extra := 0
		for _, c := range choices {
			if c.bd.TotalScore < floorScore || extra >= 4 {
				break
			}
			lk := leftoverKey(len(hand), c.indices)
			if leftSeen[lk] {
				continue
			}
			leftSeen[lk] = true
			extra++
			add(ActionPlay, c.indices, c.bd, "alt_play")
		}
		// Explicitly consider free-kicker cycling when playing <5-card pairs with <=1 discard left.
		if rc.DiscardsLeft <= 1 && !ActiveModifiers(rc).AllCardsScore && len(best.indices) < 5 {
			padded := attachFreeJunkKickers(hand, best.indices, best.bd, rc, cat)
			if len(padded) > len(best.indices) {
				add(ActionPlay, padded, EvaluatePlay(hand, padded, rc, cat), "kicker_cycle_play")
			}
		}
	}

	if rc.DiscardsLeft > 0 {
		discCands := generateDiscardCandidates(hand, best.indices, rc, cat)
		for _, d := range discCands {
			if len(actions) >= 11 {
				break
			}
			add(ActionDiscard, d, ScoreBreakdown{}, "rollout_discard")
		}
	}
	return actions
}

func runPairedRoundRollout(hand, deck []Card, actions []rolloutAction, rc RunContext, cat *Catalog, needed, nSamples int) rolloutAction {
	seed := uint64(max(rc.RoundNum, 1)*1009 + max(needed, 1)*37 + rc.PlaysLeft*19 + rc.DiscardsLeft*13 + len(deck)*7)
	for i, c := range hand {
		seed = seed*31 + uint64(c.Rank*5+int(len(c.Suit))+i)
	}
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	perm := make([]int, len(deck))
	for i := range perm {
		perm[i] = i
	}
	shuffled := make([]Card, len(deck))

	stats := make([]rolloutStats, len(actions))
	winsMatrix := make([][]bool, nSamples)
	mods := ActiveModifiers(rc)
	hasTwin := rc.HasInformant("twin_crown")
	hasSat := rc.HasInformant("saturated_set")
	hasAsc := rc.HasInformant("asceticism")

	for s := range nSamples {
		for i := len(perm) - 1; i > 0; i-- {
			j := rng.IntN(i + 1)
			perm[i], perm[j] = perm[j], perm[i]
		}
		for i, idx := range perm {
			shuffled[i] = deck[idx]
		}
		winsMatrix[s] = make([]bool, len(actions))
		for ai, act := range actions {
			won, savedP, keptAsc, growth, roundPts := simulateActionToRoundEnd(hand, shuffled, act, rc, cat, mods, needed, hasTwin, hasSat)
			winsMatrix[s][ai] = won
			stats[ai].totalScore += float64(roundPts)
			if won {
				stats[ai].wins++
				stats[ai].savedPlays += float64(savedP)
				if keptAsc {
					stats[ai].asceticism++
				}
				stats[ai].growth += float64(growth)
			}
		}
	}

	roundsLeft := max(rc.TotalRounds-rc.RoundNum, 0)
	if rc.TotalRounds <= 0 {
		roundsLeft = 6
	}
	lam := coinValueForRollout(rc.InsiderInfo, roundsLeft, rc.CharacterID == "04_bentham")
	muGrowth := 0.02 * min(1.0, float64(roundsLeft)/6.0)
	ascWeight := 0.0
	if hasAsc && roundsLeft > 0 {
		ascWeight = 0.05 * min(1.0, float64(roundsLeft)/6.0)
	}

	maxWins := 0
	for _, st := range stats {
		if st.wins > maxWins {
			maxWins = st.wins
		}
	}
	// Desperate round where 0 rollouts cleared: maximize average score.
	if maxWins == 0 {
		bestIdx := 0
		for i := 1; i < len(actions); i++ {
			if stats[i].totalScore > stats[bestIdx].totalScore {
				bestIdx = i
			}
		}
		return actions[bestIdx]
	}

	// Find highest win-rate action; require McNemar significance if beating baseline actions[0] purely on wins.
	topWinIdx := 0
	for i := 1; i < len(actions); i++ {
		if stats[i].wins > stats[topWinIdx].wins {
			topWinIdx = i
		}
	}
	anchorIdx := 0
	if topWinIdx != 0 {
		bCount, cCount := 0, 0
		for s := range nSamples {
			if winsMatrix[s][topWinIdx] && !winsMatrix[s][0] {
				bCount++
			} else if winsMatrix[s][0] && !winsMatrix[s][topWinIdx] {
				cCount++
			}
		}
		diff := float64(bCount - cCount)
		if diff >= 0.02*float64(nSamples) && diff >= 1.8*math.Sqrt(float64(max(bCount+cCount, 1))) {
			anchorIdx = topWinIdx
		}
	}

	// Within 1.5% win-rate tolerance of anchor, maximize economy (saved plays) + scaling growth + asceticism.
	tolWins := float64(stats[anchorIdx].wins) - 0.015*float64(nSamples)
	bestIdx := anchorIdx
	bestUtil := -1e9
	denom := float64(nSamples)
	for i := range actions {
		if float64(stats[i].wins) < tolWins {
			continue
		}
		winRate := float64(stats[i].wins) / denom
		util := winRate + lam*(stats[i].savedPlays/denom) + muGrowth*(stats[i].growth/denom) + ascWeight*(stats[i].asceticism/denom)
		// Slight tie-breaker on average score.
		util += (stats[i].totalScore / denom) * 1e-7
		if util > bestUtil {
			bestUtil = util
			bestIdx = i
		}
	}
	return actions[bestIdx]
}

func simulateActionToRoundEnd(
	startHand, deck []Card,
	first rolloutAction,
	rc RunContext,
	cat *Catalog,
	mods HandModifiers,
	needed int,
	hasTwin, hasSat bool,
) (won bool, savedPlays int, keptAsc bool, growth int, totalPts int) {
	hand := slices.Clone(startHand)
	p := max(rc.PlaysLeft, 1)
	d := max(rc.DiscardsLeft, 0)
	rest := needed
	offset := 0
	twinGains, satGains := 0, 0

	kind := first.kind
	idxs := first.indices
	bd := first.bd

	for {
		if kind == ActionPlay {
			rest -= bd.TotalScore
			totalPts += bd.TotalScore
			p--
			if hasTwin && isPairHandType(bd.HandType) {
				twinGains++
				growth++
			}
			if hasSat && len(bd.ScoringIndices) == 5 {
				satGains++
				growth++
			}
			if rest <= 0 {
				return true, p, d >= 3, growth, totalPts
			}
			if p <= 0 {
				return false, 0, false, growth, totalPts
			}
		} else {
			d--
		}

		// Remove played/discarded indices and draw replacements from the paired deck.
		used := make([]bool, len(hand))
		for _, idx := range idxs {
			if idx >= 0 && idx < len(hand) {
				used[idx] = true
			}
		}
		nextHand := make([]Card, 0, len(hand))
		for i, c := range hand {
			if !used[i] {
				nextHand = append(nextHand, c)
			}
		}
		drawN := min(len(idxs), len(deck)-offset)
		if drawN > 0 {
			nextHand = append(nextHand, deck[offset:offset+drawN]...)
			offset += drawN
		}
		hand = nextHand
		if len(hand) == 0 {
			return false, 0, false, growth, totalPts
		}

		stepRC := cloneRCWithGrowth(rc, twinGains, satGains, p == 1)
		stepRC.PlaysLeft = p
		stepRC.DiscardsLeft = d

		// Fast follow-up policy over representative proposals.
		bestSub, bestBD := bestProposedPlay(hand, stepRC, cat, mods)
		if bestBD.TotalScore < rest && d > 0 && (p == 1 || float64(bestBD.TotalScore*p) < float64(rest)*0.85) {
			kind = ActionDiscard
			idxs = fastFollowupDiscard(hand, bestSub, bestBD, mods)
			if len(idxs) == 0 {
				kind = ActionPlay
				idxs = bestSub
				bd = bestBD
			}
		} else {
			kind = ActionPlay
			idxs = bestSub
			bd = bestBD
		}
	}
}

func bestProposedPlay(hand []Card, rc RunContext, cat *Catalog, mods HandModifiers) ([]int, ScoreBreakdown) {
	props := proposeRolloutHands(hand, mods)
	var bestIdx []int
	var bestBD ScoreBreakdown
	bestBD.TotalScore = -1
	for _, sub := range props {
		bd := EvaluatePlay(hand, sub, rc, cat)
		if bd.TotalScore > bestBD.TotalScore {
			bestBD = bd
			bestIdx = sub
		}
	}
	if len(bestIdx) == 0 && len(hand) > 0 {
		bestIdx = []int{0}
		bestBD = EvaluatePlay(hand, bestIdx, rc, cat)
	}
	return bestIdx, bestBD
}

func fastFollowupDiscard(hand []Card, bestSub []int, bestBD ScoreBreakdown, mods HandModifiers) []int {
	keep := map[int]bool{}
	// Prefer chasing a 4-card flush if no 4+ card core yet.
	bySuit := map[Suit][]int{}
	for i, c := range hand {
		b := mergedSuitBucket(c.Suit, mods.SuitMerge)
		bySuit[b] = append(bySuit[b], i)
	}
	bestSuit := []int(nil)
	for _, grp := range bySuit {
		if len(grp) > len(bestSuit) {
			bestSuit = grp
		}
	}
	if len(bestSuit) == 4 && len(bestBD.ScoringIndices) < 4 {
		for _, idx := range bestSuit {
			keep[idx] = true
		}
	} else {
		for _, si := range bestBD.ScoringIndices {
			if si >= 0 && si < len(bestSub) {
				keep[bestSub[si]] = true
			}
		}
	}
	var drop []int
	for i := range hand {
		if !keep[i] {
			drop = append(drop, i)
		}
	}
	if len(drop) > 5 {
		slices.SortFunc(drop, func(a, b int) int { return cmp.Compare(hand[a].Rank, hand[b].Rank) })
		drop = drop[:5]
	}
	return drop
}

func coinValueForRollout(money, roundsLeft int, noInterest bool) float64 {
	if roundsLeft <= 0 {
		return 0
	}
	v := 0.04 * min(1.0, float64(roundsLeft)/6.0)
	if noInterest {
		return v * 0.7
	}
	if money < 25 {
		bonus := 0.2
		if (money+1)%5 == 0 {
			bonus = 0.5
		}
		return v * (1.0 + bonus*min(float64(roundsLeft), 4.0)/4.0)
	}
	return 0 // at/above 25 interest cap: prioritize winning safely over chasing extra coins
}

func cloneRCWithGrowth(rc RunContext, twinGains, satGains int, lastPlay bool) RunContext {
	out := rc
	if lastPlay {
		out.PlaysLeft = 1
	}
	if twinGains == 0 && satGains == 0 {
		return out
	}
	infs := slices.Clone(rc.Informants)
	for i := range infs {
		switch infs[i].ID {
		case "twin_crown":
			infs[i].AccIntegrity += float64(8 * twinGains)
		case "saturated_set":
			infs[i].AccIntegrity += float64(4 * satGains)
		}
	}
	out.Informants = infs
	return out
}

func isPairHandType(ht HandTypeID) bool {
	switch ht {
	case HandOnePair, HandTwoPair, HandThreeOfAKind, HandFullHouse, HandFourOfAKind:
		return true
	default:
		return false
	}
}

func disjointInts(a, b []int) bool {
	for _, x := range a {
		if slices.Contains(b, x) {
			return false
		}
	}
	return true
}

func leftoverKey(n int, played []int) [12]int {
	used := map[int]bool{}
	for _, idx := range played {
		used[idx] = true
	}
	var key [12]int
	for i := range key {
		key[i] = -1
	}
	pos := 0
	for i := 0; i < n && pos < len(key); i++ {
		if !used[i] {
			key[pos] = i
			pos++
		}
	}
	return key
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
