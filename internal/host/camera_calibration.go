package host

import (
	maa "github.com/MaaXYZ/maa-framework-go/v4"

	"github.com/ArsvineZhu/MaaSilverPalace/internal/c3"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/platform"
	"github.com/ArsvineZhu/MaaSilverPalace/internal/vision"
)

type cameraCalibrationAction struct{ rt *Runtime }

var _ maa.CustomActionRunner = (*cameraCalibrationAction)(nil)

func (a *cameraCalibrationAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	sess, err := platform.NewSession(ctx, a.rt.Cfg, a.rt.Paths, a.rt.Diag)
	if err != nil {
		return false
	}
	var params struct {
		Force bool `json:"force"`
	}
	if err := sess.DecodeActionParams(arg, &params); err != nil {
		return false
	}
	lay := c3.ResolveLayout(sess)
	act := c3.NewActuators(a.rt.Bus, sess.Config().C3, lay)
	servo := c3.NewCameraServo(act, c3.NewCompassSensor(lay), sess.Config().C3.Camera, sess.Paths().UserDataDir)
	cal := c3.NewMotionCalibrator(sess.Paths().UserDataDir, sess.Config().C3.Calibration)
	measured, err := c3.EnsureYawCalibration(sess, vision.NewEngine(sess, sess.Locale()), act, servo, cal, params.Force)
	if err != nil {
		a.rt.Diag.Emit("camera", "calibration_deferred", map[string]any{"err": err.Error(), "force": params.Force})
		return false
	}
	a.rt.Diag.Emit("camera", "calibration_checked", map[string]any{"measured": measured, "yaw_deg_per_px": servo.DegPerPx()})
	return true
}
