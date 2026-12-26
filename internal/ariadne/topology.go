package ariadne

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/contract"
)

//go:embed topology.json
var embeddedTopologyJSON []byte

//go:embed approach_terms.json
var embeddedApproachJSON []byte

//go:embed worldmap_layout.json
var embeddedWorldMapJSON []byte

type NodeKind string

const (
	NodeKindBlank     NodeKind = "blank"
	NodeKindTrap      NodeKind = "trap"
	NodeKindOverlay   NodeKind = "overlay"
	NodeKindAnchor    NodeKind = "anchor"
	NodeKindStackView NodeKind = "stack_view"
	NodeKindNormal    NodeKind = "normal"
)

type ChromeClass string

const (
	ChromeClassAFull      ChromeClass = "class_a_full"
	ChromeClassBEscTrap   ChromeClass = "class_b_esc_trap"
	ChromeClassCNoHome    ChromeClass = "class_c_no_home"
	ChromeClassDBackArrow ChromeClass = "class_d_back_arrow"
)

func (k NodeKind) IsNavigable() bool {
	return k == NodeKindAnchor || k == NodeKindStackView || k == NodeKindNormal
}

type OCRBucketSpec struct {
	ROI    [4]int              `json:"roi"`
	Anchor contract.AnchorMode `json:"anchor"`
}

type Topology struct {
	ReferenceResolution [2]int                   `json:"reference_resolution"`
	Globals             Globals                  `json:"globals"`
	Buckets             map[string]OCRBucketSpec `json:"buckets"`
	Nodes               []NodeSpec               `json:"nodes"`
	Edges               []EdgeSpec               `json:"edges"`
}

type Globals struct {
	HomeXY               [2]int              `json:"home_xy"`
	HomeAnchor           contract.AnchorMode `json:"home_anchor"`
	CloseXY              [2]int              `json:"close_xy"`
	CloseAnchor          contract.AnchorMode `json:"close_anchor"`
	UnstuckXY            [2]int              `json:"unstuck_xy"`
	UnstuckAnchor        contract.AnchorMode `json:"unstuck_anchor"`
	OverlayDismissXY     [2]int              `json:"overlay_dismiss_xy"`
	OverlayDismissAnchor contract.AnchorMode `json:"overlay_dismiss_anchor"`
	StuckFrameL1Max      float64             `json:"stuck_frame_l1_max"`
}

type NodeSpec struct {
	URI         StateURI            `json:"uri"`
	Kind        NodeKind            `json:"kind"`
	ChromeClass ChromeClass         `json:"chrome_class,omitempty"`
	ParentURI   StateURI            `json:"parent_uri,omitempty"`
	Bucket      string              `json:"bucket,omitempty"`
	ROI         *[4]int             `json:"roi"`
	Anchor      contract.AnchorMode `json:"anchor"`
	Keywords    map[string][]string `json:"keywords"`
	AltROI      *[4]int             `json:"alt_roi,omitempty"`
	AltAnchor   contract.AnchorMode `json:"alt_anchor,omitempty"`
	AltKeywords map[string][]string `json:"alt_keywords,omitempty"`
}

func (n NodeSpec) Rect() (contract.Rect, bool) {
	if n.ROI == nil {
		return contract.Rect{}, false
	}
	return contract.RectFromArray(*n.ROI), true
}

type TriggerParam struct {
	XY            *[2]int             `json:"xy,omitempty"`
	Anchor        contract.AnchorMode `json:"anchor,omitempty"`
	Key           string              `json:"key,omitempty"`
	Spot          string              `json:"spot,omitempty"`
	Skill         string              `json:"skill,omitempty"`
	InteractKey   string              `json:"interact_key,omitempty"`
	AllowRedline  bool                `json:"allow_redline,omitempty"`
	ApproachSkill string              `json:"approach_skill,omitempty"`
	Mode          string              `json:"mode,omitempty"`
	ClickKeywords map[string][]string `json:"click_keywords,omitempty"`
	ClickROI      *[4]int             `json:"click_roi,omitempty"`
	ClickOffsetY  int                 `json:"click_offset_y,omitempty"`
	SettleMs      int                 `json:"settle_ms,omitempty"`
}

type EdgeSpec struct {
	FromURI              StateURI     `json:"from_uri"`
	ToURI                StateURI     `json:"to_uri"`
	TriggerKind          string       `json:"trigger_kind"`
	CostKey              string       `json:"cost_key"`
	TriggerParam         TriggerParam `json:"trigger_param"`
	SplashTTLMs          int          `json:"splash_ttl_ms,omitempty"`
	ExpectedURIs         []StateURI   `json:"expected_uris"`
	PushesHistory        bool         `json:"pushes_history"`
	ReplacesStackToWorld bool         `json:"replaces_stack_to_world"`
	GrantsSpot           *string      `json:"grants_spot"`
}

type ApproachConfig struct {
	InteractPromptROI struct {
		Box    [4]int              `json:"box"`
		Anchor contract.AnchorMode `json:"anchor"`
	} `json:"interact_prompt_roi"`
	StraightWalkInteractROI struct {
		Box    [4]int              `json:"box"`
		Anchor contract.AnchorMode `json:"anchor"`
	} `json:"straight_walk_interact_roi"`
	FloatingMarkerROI struct {
		Box    [4]int              `json:"box"`
		Anchor contract.AnchorMode `json:"anchor"`
	} `json:"floating_marker_roi"`
	DefaultTerms map[string][]string          `json:"default_terms"`
	Skills       map[string]ApproachSkillSpec `json:"skills"`
}

type ApproachSkillSpec struct {
	Mode        string              `json:"mode,omitempty"`
	StepMs      int                 `json:"step_ms"`
	InteractROI *[4]int             `json:"interact_roi,omitempty"`
	FloatingROI *[4]int             `json:"floating_roi,omitempty"`
	Terms       map[string][]string `json:"terms"`
}

var (
	topoOnce   sync.Once
	cachedTopo Topology
	cachedAppr ApproachConfig
	cachedWM   WorldMapLayout
	topoErr    error
)

func DefaultTopology() (Topology, ApproachConfig, error) {
	topoOnce.Do(func() {
		if err := json.Unmarshal(embeddedTopologyJSON, &cachedTopo); err != nil {
			topoErr = fmt.Errorf("decode topology.json: %w", err)
			return
		}
		if err := json.Unmarshal(embeddedApproachJSON, &cachedAppr); err != nil {
			topoErr = fmt.Errorf("decode approach_terms.json: %w", err)
			return
		}
		if err := json.Unmarshal(embeddedWorldMapJSON, &cachedWM); err != nil {
			topoErr = fmt.Errorf("decode worldmap_layout.json: %w", err)
			return
		}
	})
	return cachedTopo, cachedAppr, topoErr
}

func DefaultWorldMapLayout() WorldMapLayout {
	_, _, _ = DefaultTopology()
	return cachedWM
}
