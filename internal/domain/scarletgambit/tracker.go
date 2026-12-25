package scarletgambit

import (
	"maps"
	"slices"
	"strings"
	"sync"
)

type SessionConfig struct {
	Difficulty        int    `json:"difficulty"`
	Character         string `json:"character"`
	Runs              int    `json:"runs"`
	FinaleMode        string `json:"finale_mode"`
	ClaimRewards      bool   `json:"claim_rewards"`
	FreeTimeRefill    string `json:"free_time_refill"`
	ReorderInformants bool   `json:"reorder_informants"`
	DryRun            bool   `json:"dry_run"`
}

// IsScheduleItemRefillAllowed 判断当前会话策略是否允许使用背包「行程计划表」补充空闲行程。
func IsScheduleItemRefillAllowed(cfg SessionConfig) bool {
	return strings.EqualFold(strings.TrimSpace(cfg.FreeTimeRefill), "schedule_item")
}

// RuntimeTracker persists run-scoped Scarlet Gambit state (informants, hand levels, wax seals,
// remaining deck, round counters, and shop state) across pipeline ticks so the solver never plays blind.
type RuntimeTracker struct {
	mu               sync.Mutex
	cfg              SessionConfig
	runsCompleted    int
	rerollsInShop    int
	runCounted       bool
	lastShopSlot     int
	lastShopInfo     int
	lastShopAttempts int
	shopBlacklist    map[int]bool

	// Live run state carried across board & shop turns.
	characterID     string
	roundNum        int
	totalRounds     int
	deckRound       int
	playsInRound    int
	maxInformants   int
	maxPlays        int
	maxDiscards     int
	baseHandSize    int
	speedChecked    bool
	refillBlocked   bool
	observedTargets map[int]int
	informants      []ActiveInformant
	handLevels      map[HandTypeID]int
	handPlayCounts  map[HandTypeID]int
	waxSeals        []string
	remainingDeck   []Card
	destroyedCards  int
	addedCards      int
	waxSealsUsed    int
}

func NewRuntimeTracker() *RuntimeTracker {
	return &RuntimeTracker{
		cfg: SessionConfig{
			Difficulty:     1,
			Character:      "auto",
			Runs:           1,
			FinaleMode:     "auto",
			ClaimRewards:   true,
			FreeTimeRefill: "none",
		},
		lastShopSlot:    -1,
		shopBlacklist:   map[int]bool{},
		observedTargets: map[int]int{},
		handLevels:      map[HandTypeID]int{},
		handPlayCounts:  map[HandTypeID]int{},
	}
}

func (rt *RuntimeTracker) Configure(cfg SessionConfig) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if cfg.Difficulty <= 0 {
		cfg.Difficulty = 1
	}
	if cfg.Runs <= 0 {
		cfg.Runs = 1
	}
	if cfg.Character == "" {
		cfg.Character = "auto"
	}
	if cfg.FinaleMode == "" {
		cfg.FinaleMode = "auto"
	}
	if strings.TrimSpace(cfg.FreeTimeRefill) == "" {
		cfg.FreeTimeRefill = "none"
	}
	rt.cfg = cfg
	rt.runsCompleted = 0
	rt.resetRunLocked(nil)
}

func (rt *RuntimeTracker) ResetRun(cat *Catalog) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.resetRunLocked(cat)
}

func (rt *RuntimeTracker) resetRunLocked(cat *Catalog) {
	rt.rerollsInShop = 0
	rt.runCounted = false
	rt.lastShopSlot = -1
	rt.lastShopInfo = 0
	rt.lastShopAttempts = 0
	rt.shopBlacklist = map[int]bool{}
	rt.roundNum = 1
	rt.totalRounds = totalRoundsForDifficulty(rt.cfg.Difficulty, cat)
	rt.deckRound = 0
	rt.playsInRound = 0
	rt.maxInformants = 0
	rt.maxPlays = 0
	rt.maxDiscards = 0
	rt.baseHandSize = 0
	rt.speedChecked = false
	rt.refillBlocked = false
	rt.observedTargets = map[int]int{}
	rt.informants = nil
	rt.handLevels = map[HandTypeID]int{}
	rt.handPlayCounts = map[HandTypeID]int{}
	rt.waxSeals = nil
	rt.remainingDeck = nil
	rt.destroyedCards = 0
	rt.addedCards = 0
	rt.waxSealsUsed = 0
	if rt.cfg.Character != "" && rt.cfg.Character != "auto" {
		rt.characterID = rt.cfg.Character
	} else if rt.characterID == "" {
		rt.characterID = "01_red_rose"
	}
}

func totalRoundsForDifficulty(diff int, cat *Catalog) int {
	if cat != nil {
		if spec, ok := cat.Difficulties[diff]; ok && spec.RegularRounds > 0 {
			return spec.RegularRounds
		}
	}
	return 0
}

func (rt *RuntimeTracker) SetDetectedCharacter(charID string) {
	if charID == "" {
		return
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.characterID = charID
}

func (rt *RuntimeTracker) NeedsSpeedCheck() bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.speedChecked {
		return false
	}
	rt.speedChecked = true
	return true
}

func (rt *RuntimeTracker) MarkRefillBlocked() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.refillBlocked = true
}

func (rt *RuntimeTracker) IsRefillBlocked() bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.refillBlocked
}

func (rt *RuntimeTracker) SyncShopSlots(occupied, maxSlots int) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if maxSlots >= 4 && maxSlots <= 9 {
		rt.maxInformants = maxSlots
	}
	// If screen shows more informants than tracked (e.g., mid-run start or missed confirmation),
	// pad with fated placeholders so the planner never tries to buy into a full board.
	for occupied > len(rt.informants) && len(rt.informants) < max(maxSlots, 6) {
		rt.informants = append(rt.informants, ActiveInformant{ID: "unknown_held", Fated: true})
	}
}

// SyncBoardContext enriches a fresh board RunContext with tracked informants, hand levels,
// wax seals, total rounds, and exact remaining deck for the current round.
func (rt *RuntimeTracker) SyncBoardContext(rc *RunContext, hand []Card, cat *Catalog) {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	if rc.RoundNum == 1 && rt.roundNum > 1 {
		rt.resetRunLocked(cat)
	}
	if rc.RoundNum > 0 {
		rt.roundNum = rc.RoundNum
	}
	if rc.TotalRounds > 0 {
		rt.totalRounds = rc.TotalRounds
	} else if rt.totalRounds <= 0 {
		rt.totalRounds = totalRoundsForDifficulty(rt.cfg.Difficulty, cat)
	}
	if rt.cfg.Character != "" && rt.cfg.Character != "auto" {
		rt.characterID = rt.cfg.Character
	}
	if rt.deckRound != rt.roundNum || len(rt.remainingDeck) == 0 {
		rt.deckRound = rt.roundNum
		rt.playsInRound = 0
		rt.remainingDeck = StandardDeck(rt.characterID)
		if rc.PlaysLeft > rt.maxPlays {
			rt.maxPlays = rc.PlaysLeft
		}
		if rc.DiscardsLeft > rt.maxDiscards {
			rt.maxDiscards = rc.DiscardsLeft
		}
		if len(hand) >= 5 {
			bonusHand := 0
			for _, inf := range rt.informants {
				if cat != nil {
					if spec, ok := cat.Informants[inf.ID]; ok {
						for _, e := range spec.Effects {
							bonusHand += e.MaxHandSizeDelta
						}
					}
				}
			}
			rt.baseHandSize = max(len(hand)-bonusHand, 5)
		}
	}
	if rc.RoundNum > 0 && rc.TargetScore >= 100 {
		if rt.observedTargets == nil {
			rt.observedTargets = map[int]int{}
		}
		rt.observedTargets[rc.RoundNum] = rc.TargetScore
	}

	rc.CharacterID = rt.characterID
	rc.TotalRounds = rt.totalRounds
	rc.MaxInformants = rt.maxInformants
	rc.MaxPlays = rt.maxPlays
	rc.MaxDiscards = rt.maxDiscards
	rc.BaseHandSize = rt.baseHandSize
	rc.ObservedTargets = maps.Clone(rt.observedTargets)
	rc.Informants = slices.Clone(rt.informants)
	rc.HandLevels = maps.Clone(rt.handLevels)
	rc.HandPlayCounts = maps.Clone(rt.handPlayCounts)
	rc.WaxSeals = slices.Clone(rt.waxSeals)
	rc.RemainingDeck = removeCardsFromPool(rt.remainingDeck, hand)
	rc.DestroyedCards = rt.destroyedCards
	rc.AddedCards = rt.addedCards
	rc.WaxSealsUsed = rt.waxSealsUsed
}

// BuildShopContext returns a complete RunContext for shop decisions with real round/build state.
func (rt *RuntimeTracker) BuildShopContext(insiderInfo int, cat *Catalog) RunContext {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	total := rt.totalRounds
	if total <= 0 {
		total = totalRoundsForDifficulty(rt.cfg.Difficulty, cat)
	}
	return RunContext{
		CharacterID:     rt.characterID,
		RoundNum:        max(rt.roundNum, 1),
		TotalRounds:     total,
		InsiderInfo:     insiderInfo,
		MaxInformants:   rt.maxInformants,
		MaxPlays:        rt.maxPlays,
		MaxDiscards:     rt.maxDiscards,
		BaseHandSize:    rt.baseHandSize,
		ObservedTargets: maps.Clone(rt.observedTargets),
		Informants:      slices.Clone(rt.informants),
		HandLevels:      maps.Clone(rt.handLevels),
		HandPlayCounts:  maps.Clone(rt.handPlayCounts),
		WaxSeals:        slices.Clone(rt.waxSeals),
		DestroyedCards:  rt.destroyedCards,
		AddedCards:      rt.addedCards,
		WaxSealsUsed:    rt.waxSealsUsed,
	}
}

func informantScalingDelta(cat *Catalog, id string) (string, float64) {
	if cat == nil {
		return "", 0
	}
	spec, ok := cat.Informants[id]
	if !ok {
		return "", 0
	}
	for _, eff := range spec.Effects {
		if eff.Scaling != nil && eff.Scaling.Delta > 0 {
			return eff.Scaling.Stat, eff.Scaling.Delta
		}
	}
	return "", 0
}

func applyTrackedDelta(inf *ActiveInformant, stat string, amount float64) {
	if amount <= 0 {
		return
	}
	switch stat {
	case "chips":
		inf.AccChips += amount
	case "integrity":
		inf.AccIntegrity += amount
	case "x_integrity":
		if inf.AccXIntegrity < 1.0 {
			inf.AccXIntegrity = 1.0
		}
		inf.AccXIntegrity += amount
	}
}

func (rt *RuntimeTracker) RecordPlay(hand []Card, playedIdxs []int, bd ScoreBreakdown, rc RunContext, cat *Catalog) {
	rt.mu.Lock()
	defer rt.mu.Unlock()

	played := make([]Card, 0, len(playedIdxs))
	for _, idx := range playedIdxs {
		if idx >= 0 && idx < len(hand) {
			played = append(played, hand[idx])
		}
	}
	rt.remainingDeck = removeCardsFromPool(rt.remainingDeck, played)
	rt.playsInRound++
	if rt.handPlayCounts == nil {
		rt.handPlayCounts = map[HandTypeID]int{}
	}
	rt.handPlayCounts[bd.HandType]++

	classified := ClassifyHand(played, cat, ActiveModifiers(rc))
	nonScoring := max(len(played)-len(classified.ScoringIndices), 0)
	isLethal := rc.RemainingNeeded() > 0 && bd.TotalScore >= rc.RemainingNeeded()

	for i := range rt.informants {
		inf := &rt.informants[i]
		stat, delta := informantScalingDelta(cat, inf.ID)
		switch inf.ID {
		case "twin_crown":
			if classified.Included[HandOnePair] {
				applyTrackedDelta(inf, stat, delta)
			}
		case "saturated_set":
			if len(classified.ScoringIndices) == 5 {
				applyTrackedDelta(inf, stat, delta)
			}
		case "solitary_crown":
			if nonScoring > 0 {
				applyTrackedDelta(inf, stat, delta*float64(nonScoring))
			}
		case "stable_structure":
			if nonScoring == 2 {
				applyTrackedDelta(inf, stat, delta)
			}
		case "rhythm_crown":
			if classified.Included[HandStraight] {
				applyTrackedDelta(inf, stat, delta)
			}
		case "win_over":
			if classified.Included[HandStraight] && hasThreeSameSuit(played, ActiveModifiers(rc).SuitMerge) {
				applyTrackedDelta(inf, stat, delta)
			}
		case "favoritism_crown":
			if bd.HandType == HandTwoPair && rt.handPlayCounts[HandTwoPair]%(2+2) == 0 {
				rt.handLevels[HandTwoPair] = max(rt.handLevels[HandTwoPair], 1) + 1
			}
		case "double_dealer":
			if rt.playsInRound == 1 && isLethal {
				applyTrackedDelta(inf, stat, delta)
			}
		case "asceticism":
			if isLethal && rc.DiscardsLeft > 2 {
				applyTrackedDelta(inf, stat, delta)
			}
		}
	}
}

func (rt *RuntimeTracker) RecordDiscard(hand []Card, discardIdxs []int, rc RunContext, cat *Catalog) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	disc := make([]Card, 0, len(discardIdxs))
	faceDisc := 0
	allFace := ActiveModifiers(rc).AllCardsAreFace
	for _, idx := range discardIdxs {
		if idx >= 0 && idx < len(hand) {
			disc = append(disc, hand[idx])
			if allFace || hand[idx].IsFace() {
				faceDisc++
			}
		}
	}
	rt.remainingDeck = removeCardsFromPool(rt.remainingDeck, disc)
	if faceDisc > 0 {
		for i := range rt.informants {
			if rt.informants[i].ID == "betrayer" {
				stat, delta := informantScalingDelta(cat, "betrayer")
				applyTrackedDelta(&rt.informants[i], stat, delta*float64(faceDisc))
			}
		}
	}
}

func (rt *RuntimeTracker) RecordShopPurchase(off ShopOffer, cat *Catalog) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if off.ItemID == "" {
		return
	}
	switch off.Kind {
	case "informant":
		for _, inf := range rt.informants {
			if inf.ID == off.ItemID {
				return
			}
		}
		initInf := ActiveInformant{ID: off.ItemID, Edition: off.Edition, Fated: off.Fated, PaidCost: off.Price}
		if spec, ok := cat.Informants[off.ItemID]; ok {
			for _, eff := range spec.Effects {
				if eff.Scaling != nil && eff.Scaling.Initial > 0 {
					switch eff.Scaling.Stat {
					case "chips":
						initInf.AccChips = eff.Scaling.Initial
					case "integrity":
						initInf.AccIntegrity = eff.Scaling.Initial
					case "x_integrity":
						initInf.AccXIntegrity = eff.Scaling.Initial
					}
				}
			}
		}
		rt.informants = append(rt.informants, initInf)
	case "drink":
		if spec, ok := cat.Drinks[off.ItemID]; ok && spec.TargetHandType != "" {
			cur := rt.handLevels[spec.TargetHandType]
			if cur < 1 {
				cur = 1
			}
			rt.handLevels[spec.TargetHandType] = cur + 1
		}
	case "wax_seal":
		rt.waxSeals = append(rt.waxSeals, off.ItemID)
	}
}

func (rt *RuntimeTracker) RemoveInformantAt(idx int) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if idx >= 0 && idx < len(rt.informants) {
		rt.informants = append(rt.informants[:idx], rt.informants[idx+1:]...)
	}
}

func (rt *RuntimeTracker) FirstWaxSeal() (string, bool) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if len(rt.waxSeals) == 0 {
		return "", false
	}
	return rt.waxSeals[0], true
}

func (rt *RuntimeTracker) RecordWaxSealUsed(spec WaxSealSpec, targets []Card, cat *Catalog) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if len(rt.waxSeals) > 0 {
		rt.waxSeals = rt.waxSeals[1:]
	}
	rt.waxSealsUsed++
	if spec.EffectKind == "destroy_cards" {
		rt.destroyedCards += len(targets)
		rt.remainingDeck = removeCardsFromPool(rt.remainingDeck, targets)
		faceDestroyed := 0
		for _, c := range targets {
			if c.IsFace() {
				faceDestroyed++
			}
		}
		if faceDestroyed > 0 {
			stat, delta := informantScalingDelta(cat, "mole")
			for i := range rt.informants {
				if rt.informants[i].ID == "mole" {
					applyTrackedDelta(&rt.informants[i], stat, delta*float64(faceDestroyed))
				}
			}
		}
	}
}

func (rt *RuntimeTracker) RecordShopBuyAttempt(slot, insiderInfo int) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if slot == rt.lastShopSlot && insiderInfo == rt.lastShopInfo {
		rt.lastShopAttempts++
		if rt.lastShopAttempts >= 2 {
			rt.shopBlacklist[slot] = true
			return false
		}
		return true
	}
	rt.lastShopSlot = slot
	rt.lastShopInfo = insiderInfo
	rt.lastShopAttempts = 1
	return true
}

func (rt *RuntimeTracker) IsShopSlotBlocked(slot int) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.shopBlacklist[slot]
}

func (rt *RuntimeTracker) Snapshot() (SessionConfig, int, int) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.cfg, rt.runsCompleted, rt.rerollsInShop
}

func (rt *RuntimeTracker) MarkRunActive() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.runCounted = false
}

func (rt *RuntimeTracker) IncrementRunOnce() int {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if !rt.runCounted {
		rt.runsCompleted++
		rt.runCounted = true
		rt.rerollsInShop = 0
	}
	return rt.runsCompleted
}

func (rt *RuntimeTracker) IncrementReroll() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.rerollsInShop++
}

func (rt *RuntimeTracker) ResetShopRerolls() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.rerollsInShop = 0
	rt.lastShopSlot = -1
	rt.lastShopAttempts = 0
	rt.shopBlacklist = map[int]bool{}
}

func removeCardsFromPool(pool, used []Card) []Card {
	if len(pool) == 0 || len(used) == 0 {
		return slices.Clone(pool)
	}
	removed := make([]bool, len(pool))
	for _, u := range used {
		for i, c := range pool {
			if !removed[i] && c.Rank == u.Rank && c.Suit == u.Suit {
				removed[i] = true
				break
			}
		}
	}
	out := make([]Card, 0, len(pool))
	for i, c := range pool {
		if !removed[i] {
			out = append(out, c)
		}
	}
	return out
}
