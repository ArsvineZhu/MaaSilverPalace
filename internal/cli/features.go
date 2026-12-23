package cli

import (
	"flag"
	"io"
	"strings"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/gifting"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/milestones"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/newspaper"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/domain/tradeport"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/host"
)

func runNewspaperNoun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("newspaper", flag.ContinueOnError)
	strategy := fs.String("strategy", "auto_synergy", "auto_synergy | quick_fill")
	dryRun := fs.Bool("dry-run", false, "dry run")
	asJSON := fs.Bool("json", false, "output JSON envelope")
	if err := fs.Parse(args); err != nil {
		return contract.ExitUsage
	}
	rt, err := host.NewRuntime("", "")
	if err != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "newspaper", nil, err)
	}
	defer rt.Close()
	lay, lErr := newspaper.LoadLayout(rt.Paths.DataPath())
	if lErr != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "newspaper", nil, lErr)
	}
	p := newspaper.DefaultParams()
	p.Strategy = *strategy
	p.DryRun = *dryRun
	res, rErr := newspaper.Execute(nil, lay, p)
	return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "newspaper", res, rErr)
}

func runGiftingNoun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gifting", flag.ContinueOnError)
	count := fs.Int("count", 1, "gifts to send")
	tier := fs.String("tier", "prefer_liked", "prefer_liked | low_only | high_only | any")
	target := fs.String("target", "any_liked", "any_liked | character id (e.g. ashley, cynthia_ii)")
	allowGifts := fs.Bool("allow-gifts", false, "authorize consuming bag gifts")
	dryRun := fs.Bool("dry-run", false, "dry run")
	asJSON := fs.Bool("json", false, "output JSON envelope")
	if err := fs.Parse(args); err != nil {
		return contract.ExitUsage
	}
	if !*allowGifts && !*dryRun {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "gifting", nil,
			contract.NewFault(contract.ErrSafetyRedlineBlocked, "gifting consumes bag gift items; pass --allow-gifts (or --dry-run)"))
	}
	rt, err := host.NewRuntime("", "")
	if err != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "gifting", nil, err)
	}
	defer rt.Close()
	lay, lErr := gifting.LoadLayout(rt.Paths.DataPath())
	if lErr != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "gifting", nil, lErr)
	}
	roster, _ := gifting.LoadCharacterRoster(rt.Paths.DataPath())
	p := gifting.DefaultParams()
	p.Count = *count
	p.Tier = *tier
	p.Target = *target
	p.DryRun = *dryRun
	res, rErr := gifting.Execute(nil, lay, roster, nil, p)
	return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "gifting", res, rErr)
}

func runMilestonesNoun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("milestones", flag.ContinueOnError)
	exploration := fs.Bool("exploration", true, "sweep district exploration boxes")
	stagePlan := fs.Bool("stage-plan", true, "sweep stage plan claims")
	achievements := fs.Bool("achievements", true, "sweep achievement pillars")
	dryRun := fs.Bool("dry-run", false, "dry run")
	asJSON := fs.Bool("json", false, "output JSON envelope")
	if err := fs.Parse(args); err != nil {
		return contract.ExitUsage
	}
	rt, err := host.NewRuntime("", "")
	if err != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "milestones", nil, err)
	}
	defer rt.Close()
	lay, lErr := milestones.LoadLayout(rt.Paths.DataPath())
	if lErr != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "milestones", nil, lErr)
	}
	p := milestones.RunParams{
		Exploration:  *exploration,
		StagePlan:    *stagePlan,
		Achievements: *achievements,
		DryRun:       *dryRun,
	}
	res, rErr := milestones.Execute(nil, lay, p)
	return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "milestones", res, rErr)
}

func runTradePortNoun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tradeport", flag.ContinueOnError)
	itemsCSV := fs.String("items", "reactor_crystals,keys", "comma-separated whitelist categories")
	minReserve := fs.Int("min-reserve", 100000, "minimum Silver Coin reserve")
	allowSilver := fs.Bool("allow-silver", false, "authorize Silver Coin expenditure")
	dryRun := fs.Bool("dry-run", false, "dry run")
	asJSON := fs.Bool("json", false, "output JSON envelope")
	if err := fs.Parse(args); err != nil {
		return contract.ExitUsage
	}
	if !*allowSilver && !*dryRun {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "tradeport", nil,
			contract.NewFault(contract.ErrSafetyRedlineBlocked, "tradeport spends Silver Coins; pass --allow-silver (or --dry-run)"))
	}
	rt, err := host.NewRuntime("", "")
	if err != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "tradeport", nil, err)
	}
	defer rt.Close()
	lay, lErr := tradeport.LoadLayout(rt.Paths.DataPath())
	if lErr != nil {
		return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "tradeport", nil, lErr)
	}
	var items []string
	for _, part := range strings.Split(*itemsCSV, ",") {
		if t := strings.TrimSpace(part); t != "" {
			items = append(items, t)
		}
	}
	p := tradeport.RunParams{
		Items:            items,
		MinSilverReserve: *minReserve,
		DryRun:           *dryRun,
	}
	res, rErr := tradeport.Execute(nil, lay, p)
	return emitResult(pickOut(*asJSON, stdout, stderr), *asJSON, "tradeport", res, rErr)
}
