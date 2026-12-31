package gifting

import (
	"encoding/json"
	"image"
	"path/filepath"
	"sync"

	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/config"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

// OfficeRecognition locates the selected guest and remembers their identity
// while the pipeline removes and restores their office assignment.
type OfficeRecognition struct {
	cfg   config.Snapshot
	paths platform.Paths
	diag  *platform.DiagStream
	mu    sync.RWMutex
	guest string
}

func NewOfficeRecognition(cfg config.Snapshot, paths platform.Paths, diag *platform.DiagStream) *OfficeRecognition {
	return &OfficeRecognition{cfg: cfg, paths: paths, diag: diag}
}

var _ maa.CustomRecognitionRunner = (*OfficeRecognition)(nil)

func (r *OfficeRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	sess, err := platform.NewSession(ctx, r.cfg, r.paths, r.diag)
	if err != nil || arg == nil {
		return nil, false
	}
	var params struct {
		Mode string `json:"mode"`
	}
	if json.Unmarshal([]byte(arg.CustomRecognitionParam), &params) != nil {
		return nil, false
	}
	img, err := rgbaFromRecoArg(sess, arg)
	if err != nil || img == nil {
		return nil, false
	}
	matcher, err := vision.LoadAvatarMatcher(filepath.Join(r.paths.ResourceRoot(), "base", "image", "avatars"))
	if err != nil {
		return nil, false
	}
	switch params.Mode {
	case "remember", "resume":
		lay, err := LoadLayout(r.paths.DataPath())
		if err != nil {
			return nil, false
		}
		roster, err := LoadCharacterRoster(r.paths.DataPath())
		if err != nil {
			return nil, false
		}
		current := IdentifySelectedCharacter(vision.NewEngine(sess, sess.Locale()), img, lay, roster, matcher)
		if current == "" {
			return nil, false
		}
		if params.Mode == "remember" {
			r.mu.Lock()
			r.guest = current
			r.mu.Unlock()
		}
		r.mu.RLock()
		guest := r.guest
		r.mu.RUnlock()
		if current == guest {
			return &maa.CustomRecognitionResult{Box: maa.Rect{510, 155, 72, 65}}, true
		}
	case "find":
		r.mu.RLock()
		guest := r.guest
		r.mu.RUnlock()
		// The selected profile is first in the invite list. The map match
		// independently confirms the remembered character before removal.
		first := matcher.MatchCircle(img, 916, 259, 40)
		if guest == "" || first.CharID != guest || first.Score < 0.40 {
			return nil, false
		}
		point, score, found := matcher.FindCircle(img, image.Rect(230, 175, 630, 600), 22, guest)
		if !found {
			return nil, false
		}
		r.diag.Emit("gifting", "office_guest_found", map[string]any{"guest": guest, "x": point.X, "y": point.Y, "score": score})
		return &maa.CustomRecognitionResult{Box: maa.Rect{point.X - 20, point.Y - 20, 40, 40}}, true
	case "portrait":
		r.mu.RLock()
		guest := r.guest
		r.mu.RUnlock()
		if guest == "" {
			return nil, false
		}
		bestScore, bestX, bestY := 0.40, 0, 0
		for _, y := range []int{259, 369, 479, 589} {
			for _, x := range []int{916, 1013, 1110, 1206} {
				match := matcher.MatchCircle(img, x, y, 40)
				if match.CharID == guest && match.Score > bestScore {
					bestScore, bestX, bestY = match.Score, x, y
				}
			}
		}
		if bestX == 0 {
			return nil, false
		}
		r.diag.Emit("gifting", "office_portrait_found", map[string]any{"guest": guest, "x": bestX, "y": bestY, "score": bestScore})
		return &maa.CustomRecognitionResult{Box: maa.Rect{bestX - 39, bestY - 42, 78, 85}}, true
	}
	return nil, false
}
