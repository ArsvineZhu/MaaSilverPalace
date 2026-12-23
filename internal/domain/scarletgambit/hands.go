package scarletgambit

import "slices"

func (c Card) BaseChips() float64 {
	if c.Rank == 14 {
		return 11
	}
	if c.Rank >= 10 {
		return 10
	}
	return float64(max(c.Rank, 0))
}

func (c Card) IsFace() bool {
	return c.Rank >= 11 && c.Rank <= 13
}

// StandardDeck builds the starting deck for a character (03_lorin 40-card no-face; 06_gratia 26 Moon + 26 Feather).
func StandardDeck(characterID string) []Card {
	var deck []Card
	switch characterID {
	case "03_lorin":
		for _, suit := range AllSuits {
			for _, rank := range []int{2, 3, 4, 5, 6, 7, 8, 9, 10, 14} {
				deck = append(deck, Card{Rank: rank, Suit: suit})
			}
		}
	case "06_gratia":
		for range 2 {
			for _, suit := range []Suit{SuitMoon, SuitFeather} {
				for rank := 2; rank <= 14; rank++ {
					deck = append(deck, Card{Rank: rank, Suit: suit})
				}
			}
		}
	default:
		for _, suit := range AllSuits {
			for rank := 2; rank <= 14; rank++ {
				deck = append(deck, Card{Rank: rank, Suit: suit})
			}
		}
	}
	return deck
}

type HandModifiers struct {
	SuitMerge             bool
	FourCardFlushStraight bool
	ShortcutStraight      bool
	AllCardsScore         bool
	AllCardsAreFace       bool
}

func ActiveModifiers(rc RunContext) HandModifiers {
	return HandModifiers{
		SuitMerge:             rc.HasInformant("alliance"),
		FourCardFlushStraight: rc.HasInformant("leniency"),
		ShortcutStraight:      rc.HasInformant("leap"),
		AllCardsScore:         rc.HasInformant("radiate"),
		AllCardsAreFace:       rc.HasInformant("ensemble_cast"),
	}
}

type ClassifiedHand struct {
	Primary        HandTypeID
	Included       map[HandTypeID]bool
	ScoringIndices []int
}

func ClassifyHand(cards []Card, cat *Catalog, mods HandModifiers) ClassifiedHand {
	res := ClassifiedHand{
		Primary:  HandHighCard,
		Included: map[HandTypeID]bool{HandHighCard: true},
	}
	if len(cards) == 0 {
		return res
	}

	rankGroups := map[int][]int{}
	var validRanks []int
	for idx, c := range cards {
		if ins, ok := cat.Insignias[c.Insignia]; ok && ins.NoRankNoSuit {
			continue
		}
		if c.Rank >= 2 && c.Rank <= 14 {
			rankGroups[c.Rank] = append(rankGroups[c.Rank], idx)
			validRanks = append(validRanks, c.Rank)
		}
	}

	var pairs, trips, quads [][]int
	for _, idxs := range rankGroups {
		if len(idxs) >= 2 {
			pairs = append(pairs, idxs)
		}
		if len(idxs) >= 3 {
			trips = append(trips, idxs)
		}
		if len(idxs) >= 4 {
			quads = append(quads, idxs)
		}
	}
	if len(pairs) >= 1 {
		res.Included[HandOnePair] = true
	}
	if len(pairs) >= 2 {
		res.Included[HandTwoPair] = true
	}
	if len(trips) >= 1 {
		res.Included[HandThreeOfAKind] = true
	}
	if len(quads) >= 1 {
		res.Included[HandFourOfAKind] = true
	}
	if len(trips) >= 1 && len(pairs) >= 2 {
		res.Included[HandFullHouse] = true
	}

	reqLen := 5
	if mods.FourCardFlushStraight {
		reqLen = 4
	}
	flushIdxs, isFlush := detectFlush(cards, cat, mods, reqLen)
	if isFlush {
		res.Included[HandFlush] = true
	}
	straightIdxs, isStraight := detectStraight(cards, cat, mods, reqLen)
	if isStraight {
		res.Included[HandStraight] = true
	}
	if isFlush && isStraight {
		res.Included[HandStraightFlush] = true
	}

	primary, coreScoring := selectPrimaryHand(res.Included, cards, validRanks, rankGroups, pairs, trips, quads, flushIdxs, straightIdxs)
	res.Primary = primary
	res.ScoringIndices = collectScoringIndices(cards, cat, mods, coreScoring)
	return res
}

func selectPrimaryHand(
	included map[HandTypeID]bool,
	cards []Card,
	validRanks []int,
	rankGroups map[int][]int,
	pairs, trips, quads [][]int,
	flushIdxs, straightIdxs []int,
) (HandTypeID, []int) {
	switch {
	case included[HandStraightFlush]:
		return HandStraightFlush, unionIndices(flushIdxs, straightIdxs)
	case included[HandFourOfAKind]:
		return HandFourOfAKind, quads[0][:4]
	case included[HandFullHouse]:
		return HandFullHouse, allRankMatchedIndices(cards, rankGroups)
	case included[HandFlush]:
		return HandFlush, flushIdxs
	case included[HandStraight]:
		return HandStraight, straightIdxs
	case included[HandThreeOfAKind]:
		return HandThreeOfAKind, trips[0][:3]
	case included[HandTwoPair]:
		return HandTwoPair, unionIndices(pairs[0][:2], pairs[1][:2])
	case included[HandOnePair]:
		return HandOnePair, pairs[0][:2]
	default:
		if len(validRanks) == 0 {
			return HandHighCard, nil
		}
		bestIdx, bestRank := 0, -1
		for i, c := range cards {
			if c.Rank > bestRank {
				bestRank, bestIdx = c.Rank, i
			}
		}
		return HandHighCard, []int{bestIdx}
	}
}

func collectScoringIndices(cards []Card, cat *Catalog, mods HandModifiers, coreScoring []int) []int {
	scoringSet := map[int]bool{}
	if mods.AllCardsScore {
		for i := range cards {
			scoringSet[i] = true
		}
	} else {
		for _, idx := range coreScoring {
			scoringSet[idx] = true
		}
		for i, c := range cards {
			if ins, ok := cat.Insignias[c.Insignia]; ok && ins.AlwaysScores {
				scoringSet[i] = true
			}
		}
	}
	var out []int
	for i := range cards {
		if scoringSet[i] {
			out = append(out, i)
		}
	}
	return out
}

func detectFlush(cards []Card, cat *Catalog, mods HandModifiers, reqLen int) ([]int, bool) {
	if len(cards) < reqLen {
		return nil, false
	}
	buckets := []Suit{SuitMoon, SuitRose, SuitSnowflake, SuitFeather}
	if mods.SuitMerge {
		// Alliance (同盟): Moon == Rose, Snowflake == Feather.
		buckets = []Suit{SuitMoon, SuitSnowflake}
	}
	for _, target := range buckets {
		var matched []int
		for i, c := range cards {
			ins, hasIns := cat.Insignias[c.Insignia]
			if hasIns && ins.NoRankNoSuit {
				continue
			}
			if (hasIns && ins.WildSuit) || suitMatchesBucket(c.Suit, target, mods.SuitMerge) {
				matched = append(matched, i)
			}
		}
		if len(matched) >= reqLen {
			return matched, true
		}
	}
	return nil, false
}

func suitMatchesBucket(s, bucket Suit, merged bool) bool {
	if s == bucket {
		return true
	}
	if !merged {
		return false
	}
	if (bucket == SuitMoon && s == SuitRose) || (bucket == SuitRose && s == SuitMoon) {
		return true
	}
	if (bucket == SuitSnowflake && s == SuitFeather) || (bucket == SuitFeather && s == SuitSnowflake) {
		return true
	}
	return false
}

func detectStraight(cards []Card, cat *Catalog, mods HandModifiers, reqLen int) ([]int, bool) {
	if len(cards) < reqLen {
		return nil, false
	}
	type rankPos struct {
		rank int
		idx  int
	}
	var items []rankPos
	for i, c := range cards {
		if ins, ok := cat.Insignias[c.Insignia]; ok && ins.NoRankNoSuit {
			continue
		}
		if c.Rank >= 2 && c.Rank <= 14 {
			items = append(items, rankPos{rank: c.Rank, idx: i})
			if c.Rank == 14 {
				items = append(items, rankPos{rank: 1, idx: i})
			}
		}
	}
	slices.SortFunc(items, func(a, b rankPos) int { return a.rank - b.rank })

	maxGap := 1
	if mods.ShortcutStraight {
		maxGap = 2
	}

	for start := range items {
		chain := []int{items[start].idx}
		usedIdx := map[int]bool{items[start].idx: true}
		prevRank := items[start].rank
		for j := start + 1; j < len(items); j++ {
			if items[j].rank == prevRank || usedIdx[items[j].idx] {
				continue
			}
			gap := items[j].rank - prevRank
			if gap >= 1 && gap <= maxGap {
				chain = append(chain, items[j].idx)
				usedIdx[items[j].idx] = true
				prevRank = items[j].rank
				if len(chain) >= reqLen {
					slices.Sort(chain)
					return chain, true
				}
			} else if gap > maxGap {
				break
			}
		}
	}
	return nil, false
}

func unionIndices(a, b []int) []int {
	seen := map[int]bool{}
	var out []int
	for _, v := range append(slices.Clone(a), b...) {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out
}

func allRankMatchedIndices(cards []Card, groups map[int][]int) []int {
	var out []int
	for i, c := range cards {
		if len(groups[c.Rank]) >= 2 {
			out = append(out, i)
		}
	}
	return out
}
