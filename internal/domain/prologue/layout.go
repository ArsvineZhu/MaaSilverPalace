package prologue

import (
	"encoding/json"
	"os"
	"time"
)

type templateSpec struct {
	ROI       [4]int  `json:"roi"`
	Threshold float64 `json:"threshold"`
}

type layout struct {
	StoryIcon                 templateSpec `json:"story_icon"`
	StoryConfirm              templateSpec `json:"story_confirm"`
	StoryHeading              [4]int       `json:"story_heading"`
	DialogueControls          [4]int       `json:"dialogue_controls"`
	DialogueText              [4]int       `json:"dialogue_text"`
	RefillModal               [4]int       `json:"refill_modal"`
	StoryIconStability        int          `json:"story_icon_stability_px"`
	DialogueMinRunes          int          `json:"dialogue_min_runes"`
	StoryWaitMS               int          `json:"story_wait_ms"`
	StoryPollMS               int          `json:"story_poll_ms"`
	StoryConfirmDelayMS       int          `json:"story_confirm_delay_ms"`
	TutorialNext              templateSpec `json:"tutorial_next"`
	TutorialConfirm           templateSpec `json:"tutorial_confirm"`
	TutorialDots              [4]int       `json:"tutorial_dots"`
	TutorialDotsMin           int          `json:"tutorial_dots_min"`
	TutorialDotsMax           int          `json:"tutorial_dots_max"`
	TutorialDotsPixels        int          `json:"tutorial_dots_pixels"`
	TutorialPageDelayMS       int          `json:"tutorial_page_delay_ms"`
	TutorialEndDelayMS        int          `json:"tutorial_end_delay_ms"`
	WorldTab                  templateSpec `json:"world_tab"`
	WorldAlt                  templateSpec `json:"world_alt"`
	InteractionFrameOffset    [4]int       `json:"interaction_frame_offset"`
	InteractionFrameThreshold float64      `json:"interaction_frame_threshold"`
	InteractionKey            templateSpec `json:"interaction_key"`
	InteractionLabelWidth     int          `json:"interaction_label_width"`
	InteractionLabelPad       int          `json:"interaction_label_padding"`
	InteractionStability      int          `json:"interaction_stability_px"`
	InteractionRepeatMS       int          `json:"interaction_repeat_ms"`
	InteractionDelayMS        int          `json:"interaction_delay_ms"`
	EarlySkillIcon            templateSpec `json:"early_skill_icon"`
	FullSkillIcon             templateSpec `json:"full_skill_icon"`
	ExecuteThreshold          float64      `json:"execute_threshold"`
	AttackRepeatMS            int          `json:"attack_repeat_ms"`
	DodgeRepeatMS             int          `json:"dodge_repeat_ms"`
	IdlePollMS                int          `json:"idle_poll_ms"`
}

func loadLayout(path string) (layout, error) {
	var cfg layout
	raw, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	return cfg, json.Unmarshal(raw, &cfg)
}

func milliseconds(ms int) time.Duration { return time.Duration(ms) * time.Millisecond }
