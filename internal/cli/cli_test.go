package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

func TestCLIJSONEnvelopeExitCodesAndRedlines(t *testing.T) {
	userDir := t.TempDir()
	t.Setenv("PI_USER_DATA_DIR", userDir)
	tmpProfile := filepath.Join(t.TempDir(), "daily_profile.json")

	cases := []struct {
		name     string
		args     []string
		wantExit int
		wantJSON bool
		wantSub  string
	}{
		{
			name:     "version_flag",
			args:     []string{"--version"},
			wantExit: contract.ExitOK,
			wantSub:  "maasp",
		},
		{
			name:     "help_flag",
			args:     []string{"--help"},
			wantExit: contract.ExitOK,
			wantSub:  "Usage:",
		},
		{
			name:     "daily_inspect_json",
			args:     []string{"daily", "inspect", "--json"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  `"command": "daily.inspect"`,
		},
		{
			name:     "daily_init_profile_json",
			args:     []string{"daily", "init-profile", "--json", tmpProfile},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  `"ok": true`,
		},
		{
			name:     "daily_plan_filtered_json",
			args:     []string{"daily", "plan", "--tasks", "mail,estate,todo", "--return-world", "--json"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  "SP_ClaimMail",
		},
		{
			name:     "game_goto_dry_run_scarlet_gambit",
			args:     []string{"game", "goto", "--dry-run", "--json", "scarlet-gambit"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  "sp://minigame/scarlet_gambit",
		},
		{
			name:     "game_observe_bilibili_json",
			args:     []string{"game", "observe", "--channel", "bilibili_cn", "--json"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  "bilibili_cn",
		},
		{
			name:     "combat_list_24_stages_json",
			args:     []string{"combat", "list", "--json"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  "fund_raising",
		},
		{
			name:     "combat_bounties_dry_run",
			args:     []string{"combat", "bounties", "--dry-run", "--json"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  "dry_run",
		},
		{
			name:     "combat_hilbert_dry_run",
			args:     []string{"combat", "hilbert", "--dry-run", "--json"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  `"ok": true`,
		},
		{
			name:     "scarlet_gambit_redline_blocks_unapproved_free_time",
			args:     []string{"minigame", "scarlet-gambit", "--claim-rewards", "--json"},
			wantExit: contract.ExitRedline,
			wantJSON: true,
			wantSub:  string(contract.ErrSafetyRedlineBlocked),
		},
		{
			name:     "coffeehouse_redline_blocks_unapproved_free_time",
			args:     []string{"minigame", "coffeehouse", "--claim-rewards", "--json"},
			wantExit: contract.ExitRedline,
			wantJSON: true,
			wantSub:  string(contract.ErrSafetyRedlineBlocked),
		},
		{
			name:     "combat_run_redline_blocks_unapproved_stamina",
			args:     []string{"combat", "run", "--category", "daily_prep", "--stage", "fund_raising", "--json"},
			wantExit: contract.ExitRedline,
			wantJSON: true,
			wantSub:  string(contract.ErrSafetyRedlineBlocked),
		},
		{
			name:     "newspaper_dry_run_json",
			args:     []string{"newspaper", "--dry-run", "--json"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  `"dry_run"`,
		},
		{
			name:     "milestones_dry_run_json",
			args:     []string{"milestones", "--dry-run", "--json"},
			wantExit: contract.ExitOK,
			wantJSON: true,
			wantSub:  `"dry_run"`,
		},
		{
			name:     "gifting_redline_blocks_unapproved_gifts",
			args:     []string{"gifting", "--json"},
			wantExit: contract.ExitRedline,
			wantJSON: true,
			wantSub:  string(contract.ErrSafetyRedlineBlocked),
		},
		{
			name:     "tradeport_redline_blocks_unapproved_silver",
			args:     []string{"tradeport", "--json"},
			wantExit: contract.ExitRedline,
			wantJSON: true,
			wantSub:  string(contract.ErrSafetyRedlineBlocked),
		},
		{
			name:     "unknown_top_command",
			args:     []string{"nonexistent-noun", "verb"},
			wantExit: contract.ExitUsage,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var outBuf, errBuf bytes.Buffer
			code := Execute(tc.args, &outBuf, &errBuf)
			if code != tc.wantExit {
				t.Fatalf("Execute(%v) exit = %d, want %d\nstdout=%s\nstderr=%s", tc.args, code, tc.wantExit, outBuf.String(), errBuf.String())
			}
			combined := outBuf.String() + errBuf.String()
			if tc.wantSub != "" && !strings.Contains(combined, tc.wantSub) {
				t.Fatalf("Execute(%v) output missing %q:\n%s", tc.args, tc.wantSub, combined)
			}
			if tc.wantJSON {
				var parsed map[string]any
				if err := json.Unmarshal(outBuf.Bytes(), &parsed); err != nil {
					t.Fatalf("invalid JSON envelope on stdout: %v\nraw=%s", err, outBuf.String())
				}
			}
		})
	}
}
