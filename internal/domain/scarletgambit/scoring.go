package scarletgambit

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
)

type ScoreBreakdown struct {
	HandType       HandTypeID `json:"hand_type"`
	Chips          float64    `json:"chips"`
	Integrity      float64    `json:"integrity"`
	TotalScore     int        `json:"total_score"`
	ScalingDelta   float64    `json:"scaling_delta"`
	ScoringIndices []int      `json:"scoring_indices"`
}

// EvaluatePlay runs the exact 4-step Scarlet Gambit scoring pipeline on playedIndices from fullHand.
func EvaluatePlay(fullHand []Card, playedIndices []int, rc RunContext, cat *Catalog) ScoreBreakdown {
	if len(playedIndices) == 0 || cat == nil {
		return ScoreBreakdown{HandType: HandHighCard}
	}
	played := make([]Card, 0, len(playedIndices))
	playedSet := map[int]bool{}
	for _, idx := range playedIndices {
		if idx >= 0 && idx < len(fullHand) {
			played = append(played, fullHand[idx])
			playedSet[idx] = true
		}
	}
	var held []Card
	for i, c := range fullHand {
		if !playedSet[i] {
			held = append(held, c)
		}
	}

	mods := ActiveModifiers(rc)
	classified := ClassifyHand(played, cat, mods)
	htSpec, ok := cat.HandTypes[classified.Primary]
	if !ok {
		htSpec = HandTypeSpec{ID: HandHighCard, BaseChips: 5, BaseIntegrity: 1, ChipsPerLevel: 10, IntegrityPerLevel: 1}
	}

	// Step 1: Base hand value + level upgrades.
	lv := rc.HandLevel(classified.Primary)
	chips := htSpec.BaseChips + float64(lv-1)*htSpec.ChipsPerLevel
	integrity := htSpec.BaseIntegrity + float64(lv-1)*htSpec.IntegrityPerLevel
	var scalingGain float64

	scoringSet := map[int]bool{}
	for _, sIdx := range classified.ScoringIndices {
		scoringSet[sIdx] = true
	}

	chips, integrity = scorePlayedCards(chips, integrity, played, scoringSet, classified, mods, rc, cat)
	chips, integrity = scoreHeldCards(chips, integrity, held, mods, rc, cat)
	chips, integrity, scalingGain = scoreInformantPanel(chips, integrity, lv, played, classified, rc, cat)

	total := int(math.Round(chips * integrity))
	return ScoreBreakdown{
		HandType:       classified.Primary,
		Chips:          chips,
		Integrity:      integrity,
		TotalScore:     total,
		ScalingDelta:   scalingGain,
		ScoringIndices: classified.ScoringIndices,
	}
}

// RecommendInformantOrder sorts informants left/top-to-bottom: utility/+Chips (0) -> +Integrity (1) -> mixed +Int & xInt (2) -> pure xIntegrity (3).
func RecommendInformantOrder(infs []ActiveInformant, cat *Catalog) []ActiveInformant {
	cloned := slices.Clone(infs)
	tierOf := func(inf ActiveInformant) int {
		var hasAddInt, hasMulInt bool
		if inf.AccIntegrity > 0 || inf.Edition == EditionCunning {
			hasAddInt = true
		}
		if inf.AccXIntegrity > 1.0 || inf.Edition == EditionDelight {
			hasMulInt = true
		}
		if spec, ok := cat.Informants[inf.ID]; ok {
			for _, e := range spec.Effects {
				if e.Integrity > 0 || (e.Scaling != nil && e.Scaling.Stat == "integrity") {
					hasAddInt = true
				}
				if e.XIntegrity > 1.0 || (e.Scaling != nil && e.Scaling.Stat == "x_integrity") {
					hasMulInt = true
				}
			}
		}
		switch {
		case hasAddInt && hasMulInt:
			return 2
		case hasMulInt:
			return 3
		case hasAddInt:
			return 1
		default:
			return 0
		}
	}
	slices.SortStableFunc(cloned, func(a, b ActiveInformant) int {
		return cmp.Compare(tierOf(a), tierOf(b))
	})
	return cloned
}

func applyEdition(chips, integrity float64, ed EditionID) (float64, float64) {
	switch ed {
	case EditionFear:
		return chips + 50.0, integrity
	case EditionCunning:
		return chips, integrity + 10.0
	case EditionDelight:
		return chips, integrity * 1.5
	default:
		return chips, integrity
	}
}

func countCardRetriggers(card Card, played []Card, classified ClassifiedHand, rc RunContext, cat *Catalog) int {
	retriggers := 0
	mods := ActiveModifiers(rc)
	for _, actInf := range rc.Informants {
		spec, ok := cat.Informants[actInf.ID]
		if !ok {
			continue
		}
		for _, eff := range spec.Effects {
			if eff.Retriggers > 0 && matchesCardFilters(card, eff, mods) &&
				matchesHandCounts(eff, len(played), len(classified.ScoringIndices), played, classified.ScoringIndices) &&
				matchesHandCondition(eff.HandCondition, classified) {
				retriggers += eff.Retriggers
			}
		}
	}
	return retriggers
}

func matchesHandCondition(cond *HandConditionSpec, classified ClassifiedHand) bool {
	if cond == nil || len(cond.HandTypes) == 0 {
		return true
	}
	if cond.Mode == "exact" {
		return slices.Contains(cond.HandTypes, classified.Primary)
	}
	for _, ht := range cond.HandTypes {
		if classified.Included[ht] {
			return true
		}
	}
	return false
}

func matchesHandCounts(eff InformantEffectSpec, playedLen, scoringLen int, played []Card, scoringIndices []int) bool {
	if eff.MinPlayedCards > 0 && playedLen < eff.MinPlayedCards {
		return false
	}
	if eff.MaxPlayedCards > 0 && playedLen > eff.MaxPlayedCards {
		return false
	}
	if eff.MinScoringCards > 0 && scoringLen < eff.MinScoringCards {
		return false
	}
	if eff.MaxScoringCards > 0 && scoringLen > eff.MaxScoringCards {
		return false
	}
	if eff.MinDistinctRanks > 0 {
		ranks := map[int]bool{}
		for _, idx := range scoringIndices {
			if idx >= 0 && idx < len(played) && played[idx].Rank >= 2 && played[idx].Rank <= 14 {
				ranks[played[idx].Rank] = true
			}
		}
		if len(ranks) < eff.MinDistinctRanks || len(ranks) != len(scoringIndices) {
			return false
		}
	}
	return true
}

func matchesCardFilters(card Card, eff InformantEffectSpec, mods HandModifiers) bool {
	if len(eff.SuitFilter) > 0 {
		matchedSuit := false
		for _, s := range eff.SuitFilter {
			if suitMatchesBucket(card.Suit, s, mods.SuitMerge) {
				matchedSuit = true
				break
			}
		}
		if !matchedSuit {
			return false
		}
	}
	if len(eff.RankFilter) > 0 {
		matchedRank := false
		for _, tok := range eff.RankFilter {
			if rankMatchesToken(card.Rank, tok, mods.AllCardsAreFace) {
				matchedRank = true
				break
			}
		}
		if !matchedRank {
			return false
		}
	}
	if len(eff.InsigniaFilter) > 0 && !slices.Contains(eff.InsigniaFilter, card.Insignia) {
		return false
	}
	if len(eff.EditionFilter) > 0 && !slices.Contains(eff.EditionFilter, card.Edition) {
		return false
	}
	return true
}

func rankMatchesToken(rank int, tok string, allFace bool) bool {
	switch strings.ToLower(tok) {
	case "face":
		return allFace || (rank >= 11 && rank <= 13)
	case "number":
		return rank >= 2 && rank <= 10
	case "even":
		return rank >= 2 && rank <= 10 && rank%2 == 0
	case "odd":
		return (rank >= 3 && rank <= 9 && rank%2 == 1) || rank == 14
	case "a":
		return rank == 14
	case "k":
		return rank == 13
	case "q":
		return rank == 12
	case "j":
		return rank == 11
	default:
		if n, err := strconv.Atoi(tok); err == nil {
			return rank == n
		}
		return false
	}
}

func scorePlayedCards(
	chips, integrity float64,
	played []Card,
	scoringSet map[int]bool,
	classified ClassifiedHand,
	mods HandModifiers,
	rc RunContext,
	cat *Catalog,
) (float64, float64) {
	for pIdx, card := range played {
		if !scoringSet[pIdx] {
			continue
		}
		triggers := 1 + countCardRetriggers(card, played, classified, rc, cat)
		for range triggers {
			chips += card.BaseChips()
			if ins, hasIns := cat.Insignias[card.Insignia]; hasIns && ins.Trigger == "on_scored_card" {
				chips += ins.Chips
				integrity += ins.Integrity
				if ins.ID == "opportune_chance" {
					integrity += 4.0 // 20% * +20 Integrity EV
				}
				if ins.XIntegrity > 0 && ins.XIntegrity != 1 {
					integrity *= ins.XIntegrity
				}
			}
			chips, integrity = applyEdition(chips, integrity, card.Edition)
			chips, integrity = applyScoredCardInformants(chips, integrity, card, played, classified, mods, rc, cat)
		}
	}
	return chips, integrity
}

func applyScoredCardInformants(
	chips, integrity float64,
	card Card,
	played []Card,
	classified ClassifiedHand,
	mods HandModifiers,
	rc RunContext,
	cat *Catalog,
) (float64, float64) {
	for _, actInf := range rc.Informants {
		spec, hasSpec := cat.Informants[actInf.ID]
		if !hasSpec {
			continue
		}
		if actInf.ID == "crown_prince" && card.Insignia != "" {
			continue
		}
		for _, eff := range spec.Effects {
			if eff.Trigger != "on_scored_card" {
				continue
			}
			if !matchesCardFilters(card, eff, mods) || !matchesHandCounts(eff, len(played), len(classified.ScoringIndices), played, classified.ScoringIndices) || !matchesHandCondition(eff.HandCondition, classified) {
				continue
			}
			prob := 1.0
			if eff.Probability > 0 {
				prob = eff.Probability
			}
			chips += eff.Chips * prob
			integrity += eff.Integrity * prob
			if eff.XIntegrity > 0 && eff.XIntegrity != 1 {
				integrity *= 1.0 + (eff.XIntegrity-1.0)*prob
			}
		}
	}
	return chips, integrity
}

func scoreHeldCards(chips, integrity float64, held []Card, mods HandModifiers, rc RunContext, cat *Catalog) (float64, float64) {
	for _, hCard := range held {
		if ins, hasIns := cat.Insignias[hCard.Insignia]; hasIns && ins.Trigger == "on_held_card" {
			chips += ins.Chips
			integrity += ins.Integrity
			if ins.XIntegrity > 0 && ins.XIntegrity != 1 {
				integrity *= ins.XIntegrity
			}
		}
		for _, actInf := range rc.Informants {
			spec, hasSpec := cat.Informants[actInf.ID]
			if !hasSpec {
				continue
			}
			for _, eff := range spec.Effects {
				if eff.Trigger == "on_held_card" && matchesCardFilters(hCard, eff, mods) {
					chips += eff.Chips
					integrity += eff.Integrity
					if eff.XIntegrity > 0 && eff.XIntegrity != 1 {
						integrity *= eff.XIntegrity
					}
				}
			}
		}
	}
	return chips, integrity
}

func scoreInformantPanel(
	chips, integrity float64,
	lv int,
	played []Card,
	classified ClassifiedHand,
	rc RunContext,
	cat *Catalog,
) (float64, float64, float64) {
	var scalingGain float64
	nonScoringCount := max(len(played)-len(classified.ScoringIndices), 0)
	for _, actInf := range rc.Informants {
		chips += actInf.AccChips
		integrity += actInf.AccIntegrity
		if spec, hasSpec := cat.Informants[actInf.ID]; hasSpec {
			var dScale float64
			chips, integrity, dScale = applyInformantPanelEffects(chips, integrity, actInf.ID, nonScoringCount, played, classified, rc, spec.Effects)
			scalingGain += dScale
		}
		chips, integrity = applyDynamicInformantFormula(chips, integrity, lv, actInf, rc, cat)
		chips, integrity = applyEdition(chips, integrity, actInf.Edition)
	}
	return chips, integrity, scalingGain
}

func mergedSuitBucket(s Suit, suitMerged bool) Suit {
	if !suitMerged {
		return s
	}
	switch s {
	case SuitRose:
		return SuitMoon
	case SuitFeather:
		return SuitSnowflake
	default:
		return s
	}
}

func hasThreeSameSuit(played []Card, suitMerged bool) bool {
	counts := map[Suit]int{}
	for _, c := range played {
		bucket := mergedSuitBucket(c.Suit, suitMerged)
		counts[bucket]++
		if counts[bucket] >= 3 {
			return true
		}
	}
	return false
}

func applyInformantPanelEffects(
	chips, integrity float64,
	infID string,
	nonScoringCount int,
	played []Card,
	classified ClassifiedHand,
	rc RunContext,
	effects []InformantEffectSpec,
) (float64, float64, float64) {
	var scalingGain float64
	// Guard special conditional informants whose conditions live in game rules.
	switch infID {
	case "desperation_crown":
		if rc.DiscardsLeft < 2 {
			return chips, integrity, 0
		}
	case "last_stand":
		if rc.PlaysLeft != 1 {
			return chips, integrity, 0
		}
	case "stable_structure":
		if nonScoringCount != 2 {
			return chips, integrity, 0
		}
	case "win_over":
		if !hasThreeSameSuit(played, ActiveModifiers(rc).SuitMerge) {
			return chips, integrity, 0
		}
	}

	for _, eff := range effects {
		if !matchesHandCounts(eff, len(played), len(classified.ScoringIndices), played, classified.ScoringIndices) || !matchesHandCondition(eff.HandCondition, classified) {
			continue
		}
		switch eff.Trigger {
		case "per_non_scoring_card":
			chips += eff.Chips * float64(nonScoringCount)
			integrity += eff.Integrity * float64(nonScoringCount)
			if eff.Scaling != nil && nonScoringCount > 0 {
				delta := eff.Scaling.Delta * float64(nonScoringCount)
				scalingGain += delta
				switch eff.Scaling.Stat {
				case "chips":
					chips += delta
				case "integrity":
					integrity += delta
				}
			}
		case "per_remaining_discard":
			chips += eff.Chips * float64(max(rc.DiscardsLeft, 0))
			integrity += eff.Integrity * float64(max(rc.DiscardsLeft, 0))
		case "per_remaining_play":
			rem := max(rc.PlaysLeft-1, 0)
			chips += eff.Chips * float64(rem)
			integrity += eff.Integrity * float64(rem)
		case "per_played_card":
			chips += eff.Chips * float64(len(played))
			integrity += eff.Integrity * float64(len(played))
		case "on_hand_played":
			prob := 1.0
			if eff.Probability > 0 {
				prob = eff.Probability
			}
			chips += eff.Chips * prob
			integrity += eff.Integrity * prob
			if eff.XIntegrity > 0 && eff.XIntegrity != 1 {
				integrity *= 1.0 + (eff.XIntegrity-1.0)*prob
			}
			if eff.Scaling != nil {
				scalingGain += eff.Scaling.Delta * prob
				switch eff.Scaling.Stat {
				case "chips":
					chips += eff.Scaling.Delta * prob
				case "integrity":
					integrity += eff.Scaling.Delta * prob
				case "x_integrity":
					integrity *= 1.0 + eff.Scaling.Delta*prob
				}
			}
		}
	}
	return chips, integrity, scalingGain
}

func applyDynamicInformantFormula(chips, integrity float64, lv int, actInf ActiveInformant, rc RunContext, cat *Catalog) (float64, float64) {
	switch actInf.ID {
	case "accomplice":
		integrity += 3.0 * float64(len(rc.Informants))
	case "credibility_crown":
		var lvSum int
		for ht := range cat.HandTypes {
			lvSum += rc.HandLevel(ht)
		}
		integrity += 2.0 * float64(lvSum)
	case "higher_education":
		chips += 15.0 * float64(lv)
	case "assassin":
		integrity += max(0, 10.0*float64(rc.DestroyedCards)-actInf.AccIntegrity)
	case "bandit":
		chips += max(0, 20.0*float64(rc.DestroyedCards)-actInf.AccChips)
	case "wax_seal_collector":
		mult := max(actInf.AccXIntegrity, 1.0+0.1*float64(rc.WaxSealsUsed))
		if mult > 1.0 {
			integrity *= mult
		}
	case "philanthropy":
		mult := max(actInf.AccXIntegrity, 1.0+0.2*float64(rc.AddedCards))
		if mult > 1.0 {
			integrity *= mult
		}
	default:
		if actInf.AccXIntegrity > 1.0 {
			integrity *= actInf.AccXIntegrity
		}
	}
	return chips, integrity
}
