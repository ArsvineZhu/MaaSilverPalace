from __future__ import annotations

from collections.abc import Sequence

from .types import Card, HandClassification, HandType, Insignia, Rank, Suit

WHEEL_RANKS: frozenset[Rank] = frozenset({Rank.ACE, Rank.TWO, Rank.THREE, Rank.FOUR, Rank.FIVE})


def _is_straight_ranks(
    rank_ints_sorted: list[int],
    *,
    required_len: int,
    shortcut: bool,
) -> bool:
    """Check whether sorted distinct rank integers form a Straight (regular, wheel, or Shortcut)."""
    if len(rank_ints_sorted) < required_len:
        return False
    max_gap = 2 if shortcut else 1

    # Check standard ascending runs
    run = 1
    for i in range(1, len(rank_ints_sorted)):
        diff = rank_ints_sorted[i] - rank_ints_sorted[i - 1]
        if 1 <= diff <= max_gap:
            run += 1
            if run >= required_len:
                return True
        else:
            run = 1

    # Check wheel (Ace counts as 1)
    if int(Rank.ACE) in rank_ints_sorted:
        low_sorted = sorted({1 if r == int(Rank.ACE) else r for r in rank_ints_sorted})
        run = 1
        for i in range(1, len(low_sorted)):
            diff = low_sorted[i] - low_sorted[i - 1]
            if 1 <= diff <= max_gap:
                run += 1
                if run >= required_len:
                    return True
            else:
                run = 1
    return False


def classify_hand(
    cards: Sequence[Card],
    *,
    suit_merge: bool = False,
    four_card_flush_straight: bool = False,
    shortcut_straight: bool = False,
    all_cards_score: bool = False,
) -> HandClassification:
    """Classify 1..5 played cards into one of the 9 Scarlet Gambit hand types.

    Supports base rules plus passive Informant modifiers (`alliance` suit merge,
    `leniency` 4-card Flush/Straight, `leap` Shortcut straights, `radiate` Splash).
    """
    n = len(cards)
    if n < 1 or n > 5:
        raise ValueError(f"A played hand must contain 1..5 cards, got {n}")

    # Fast path for standard rules with no Chaos/Morph/special Insignias (99% of subsets)
    if not (suit_merge or four_card_flush_straight or shortcut_straight or all_cards_score):
        all_plain = True
        for c in cards:
            if c.insignia is not Insignia.NONE or c.rank is None or c.suit is None:
                all_plain = False
                break
        if all_plain:
            return _classify_hand_plain(cards, n)

    always_score_indices: list[int] = []
    regular_indices: list[int] = []
    for i, card in enumerate(cards):
        if card.is_chaos:
            always_score_indices.append(i)
        else:
            regular_indices.append(i)
            if card.always_scores:
                always_score_indices.append(i)

    if not regular_indices:
        scoring = tuple(sorted(set(always_score_indices)))
        return HandClassification(
            hand_type=HandType.HIGH_CARD,
            scoring_indices=scoring,
            non_scoring_indices=(),
            included_hands=frozenset({HandType.HIGH_CARD}),
        )

    rank_groups: dict[Rank, list[int]] = {}
    for idx in regular_indices:
        r = cards[idx].rank
        if r is not None:
            rank_groups.setdefault(r, []).append(idx)

    sorted_groups = sorted(
        rank_groups.items(),
        key=lambda kv: (len(kv[1]), int(kv[0])),
        reverse=True,
    )
    counts = [len(idxs) for _, idxs in sorted_groups]

    req_fs = 4 if four_card_flush_straight else 5

    # Flush check (supports Morph wild suit & Alliance suit merge)
    is_flush = False
    flush_indices: list[int] = []
    if len(regular_indices) >= req_fs:
        suits_to_check = (Suit.MOON, Suit.SNOWFLAKE) if suit_merge else tuple(Suit)
        for suit in suits_to_check:
            matched = [idx for idx in regular_indices if cards[idx].matches_suit(suit, suit_merge=suit_merge)]
            if len(matched) >= req_fs:
                is_flush = True
                flush_indices = matched
                break

    # Straight check (broadway, wheel, optional 4-card Leniency, optional 1-gap Leap)
    is_straight = False
    straight_indices: list[int] = []
    if len(rank_groups) >= req_fs:
        rank_ints = sorted(int(r) for r in rank_groups)
        if _is_straight_ranks(rank_ints, required_len=req_fs, shortcut=shortcut_straight):
            is_straight = True
            straight_indices = list(regular_indices)

    # Included hand types (for "includes ..." Informant conditions)
    included: set[HandType] = set()
    if counts and counts[0] >= 2:
        included.add(HandType.ONE_PAIR)
    if len(counts) >= 2 and counts[0] >= 2 and counts[1] >= 2:
        included.add(HandType.TWO_PAIR)
    if counts and counts[0] >= 3:
        included.add(HandType.THREE_OF_A_KIND)
    if len(counts) >= 2 and counts[0] >= 3 and counts[1] >= 2:
        included.add(HandType.FULL_HOUSE)
    if counts and counts[0] >= 4:
        included.add(HandType.FOUR_OF_A_KIND)
    if is_flush:
        included.add(HandType.FLUSH)
    if is_straight:
        included.add(HandType.STRAIGHT)
    if is_flush and is_straight:
        included.add(HandType.STRAIGHT_FLUSH)

    # Select highest-ranking hand type and exact scoring cards
    if is_flush and is_straight:
        hand_type = HandType.STRAIGHT_FLUSH
        core_scoring = list(set(flush_indices) | set(straight_indices))
    elif counts and counts[0] >= 4:
        hand_type = HandType.FOUR_OF_A_KIND
        core_scoring = list(sorted_groups[0][1][:4])
    elif len(counts) >= 2 and counts[0] >= 3 and counts[1] >= 2:
        hand_type = HandType.FULL_HOUSE
        core_scoring = list(sorted_groups[0][1][:3]) + list(sorted_groups[1][1][:2])
    elif is_flush:
        hand_type = HandType.FLUSH
        core_scoring = flush_indices
    elif is_straight:
        hand_type = HandType.STRAIGHT
        core_scoring = straight_indices
    elif counts and counts[0] >= 3:
        hand_type = HandType.THREE_OF_A_KIND
        core_scoring = list(sorted_groups[0][1][:3])
    elif len(counts) >= 2 and counts[0] >= 2 and counts[1] >= 2:
        hand_type = HandType.TWO_PAIR
        core_scoring = list(sorted_groups[0][1][:2]) + list(sorted_groups[1][1][:2])
    elif counts and counts[0] >= 2:
        hand_type = HandType.ONE_PAIR
        core_scoring = list(sorted_groups[0][1][:2])
    else:
        hand_type = HandType.HIGH_CARD
        best_idx = max(
            regular_indices,
            key=lambda i: (
                int(r) if (r := cards[i].rank) is not None else 0,
                -i,
            ),
        )
        core_scoring = [best_idx]

    included.add(hand_type)

    if all_cards_score:
        scoring_indices = tuple(range(n))
        non_scoring_indices: tuple[int, ...] = ()
    else:
        scoring_set = set(core_scoring) | set(always_score_indices)
        scoring_indices = tuple(sorted(scoring_set))
        non_scoring_indices = tuple(i for i in range(n) if i not in scoring_set)

    return HandClassification(
        hand_type=hand_type,
        scoring_indices=scoring_indices,
        non_scoring_indices=non_scoring_indices,
        included_hands=frozenset(included),
    )


_INC_HIGH_CARD = frozenset({HandType.HIGH_CARD})
_INC_ONE_PAIR = frozenset({HandType.ONE_PAIR})
_INC_TWO_PAIR = frozenset({HandType.ONE_PAIR, HandType.TWO_PAIR})
_INC_THREE = frozenset({HandType.ONE_PAIR, HandType.THREE_OF_A_KIND})
_INC_STRAIGHT = frozenset({HandType.STRAIGHT})
_INC_FLUSH = frozenset({HandType.FLUSH})
_INC_FULL_HOUSE = frozenset(
    {HandType.ONE_PAIR, HandType.TWO_PAIR, HandType.THREE_OF_A_KIND, HandType.FULL_HOUSE}
)
_INC_FOUR = frozenset({HandType.ONE_PAIR, HandType.THREE_OF_A_KIND, HandType.FOUR_OF_A_KIND})
_INC_STRAIGHT_FLUSH = frozenset({HandType.STRAIGHT, HandType.FLUSH, HandType.STRAIGHT_FLUSH})
_ALL_5_TUPLE = (0, 1, 2, 3, 4)


def _classify_hand_plain(cards: Sequence[Card], n: int) -> HandClassification:
    """Zero-overhead fast classifier for 1..5 standard (non-Insignia) cards."""
    if n == 1:
        return HandClassification(HandType.HIGH_CARD, (0,), (), _INC_HIGH_CARD)

    rank_groups: dict[int, list[int]] = {}
    first_suit = cards[0].suit
    same_suit = n == 5
    max_rank = -1
    max_idx = 0
    min_rank = 99
    for i in range(n):
        c = cards[i]
        r_obj = c.rank
        assert r_obj is not None
        r = int(r_obj)
        if r > max_rank:
            max_rank = r
            max_idx = i
        if r < min_rank:
            min_rank = r
        if same_suit and c.suit is not first_suit:
            same_suit = False
        grp = rank_groups.get(r)
        if grp is None:
            rank_groups[r] = [i]
        else:
            grp.append(i)

    distinct = len(rank_groups)
    if distinct == n:
        # All distinct ranks: Straight Flush, Flush, Straight, or High Card
        if n == 5:
            is_straight = (max_rank - min_rank == 4) or (
                max_rank == 14
                and min_rank == 2
                and (
                    14 in rank_groups
                    and 5 in rank_groups
                    and 4 in rank_groups
                    and 3 in rank_groups
                    and 2 in rank_groups
                )
            )
            if same_suit and is_straight:
                return HandClassification(HandType.STRAIGHT_FLUSH, _ALL_5_TUPLE, (), _INC_STRAIGHT_FLUSH)
            if same_suit:
                return HandClassification(HandType.FLUSH, _ALL_5_TUPLE, (), _INC_FLUSH)
            if is_straight:
                return HandClassification(HandType.STRAIGHT, _ALL_5_TUPLE, (), _INC_STRAIGHT)
        non_sc = tuple(i for i in range(n) if i != max_idx)
        return HandClassification(HandType.HIGH_CARD, (max_idx,), non_sc, _INC_HIGH_CARD)

    # At least one duplicate rank: find top 2 groups without lambda sorting
    top1_len = 0
    top1_r = -1
    top1_idxs: list[int] = []
    top2_len = 0
    top2_r = -1
    top2_idxs: list[int] = []
    for r, idxs in rank_groups.items():
        ln = len(idxs)
        if ln > top1_len or (ln == top1_len and r > top1_r):
            top2_len, top2_r, top2_idxs = top1_len, top1_r, top1_idxs
            top1_len, top1_r, top1_idxs = ln, r, idxs
        elif ln > top2_len or (ln == top2_len and r > top2_r):
            top2_len, top2_r, top2_idxs = ln, r, idxs

    if top1_len >= 4:
        sc_set = set(top1_idxs[:4])
        sc = tuple(sorted(sc_set))
        non_sc = tuple(i for i in range(n) if i not in sc_set)
        if same_suit:
            return HandClassification(HandType.FOUR_OF_A_KIND, sc, non_sc, _INC_FOUR | _INC_FLUSH)
        return HandClassification(HandType.FOUR_OF_A_KIND, sc, non_sc, _INC_FOUR)
    if top1_len == 3 and top2_len >= 2:
        if same_suit:
            return HandClassification(HandType.FULL_HOUSE, _ALL_5_TUPLE, (), _INC_FULL_HOUSE | _INC_FLUSH)
        return HandClassification(HandType.FULL_HOUSE, _ALL_5_TUPLE, (), _INC_FULL_HOUSE)
    if same_suit:
        inc: set[HandType] = {HandType.FLUSH, HandType.ONE_PAIR}
        if top1_len >= 3:
            inc.add(HandType.THREE_OF_A_KIND)
        if top2_len >= 2:
            inc.add(HandType.TWO_PAIR)
        return HandClassification(HandType.FLUSH, _ALL_5_TUPLE, (), frozenset(inc))
    if top1_len == 3:
        sc = tuple(top1_idxs)
        sc_set = set(top1_idxs)
        non_sc = tuple(i for i in range(n) if i not in sc_set)
        return HandClassification(HandType.THREE_OF_A_KIND, sc, non_sc, _INC_THREE)
    if top1_len == 2 and top2_len == 2:
        sc_set = set(top1_idxs) | set(top2_idxs)
        sc = tuple(sorted(sc_set))
        non_sc = tuple(i for i in range(n) if i not in sc_set)
        return HandClassification(HandType.TWO_PAIR, sc, non_sc, _INC_TWO_PAIR)
    sc = tuple(top1_idxs)
    sc_set = set(top1_idxs)
    non_sc = tuple(i for i in range(n) if i not in sc_set)
    return HandClassification(HandType.ONE_PAIR, sc, non_sc, _INC_ONE_PAIR)
