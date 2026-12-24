//go:build !windows

package platform

import "time"

type virtualGamepad struct{}

func (g *virtualGamepad) ensureConnected() bool          { return false }
func (g *virtualGamepad) close()                         {}
func (g *virtualGamepad) tapButton(_ int32, _ int) bool  { return false }
func (g *virtualGamepad) tapTrigger(_ int32, _ int) bool { return false }
func (g *virtualGamepad) holdStick(_, _, _ int32, _ time.Duration, _ func(time.Duration) error) bool {
	return false
}
func (g *virtualGamepad) holdStickWithButton(_, _, _, _ int32, _, _ time.Duration, _ bool, _ func(time.Duration) error) bool {
	return false
}
