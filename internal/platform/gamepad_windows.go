//go:build windows

package platform

import (
	"sync"
	"time"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/MaaXYZ/maa-framework-go/v4/controller/win32"
)

type virtualGamepad struct {
	mu        sync.Mutex
	probed    bool
	available bool
	ctrl      *maa.Controller
}

func (g *virtualGamepad) ensureConnected() (ok bool) {
	if !maa.IsInited() {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.probed {
		return g.available && g.ctrl != nil
	}
	g.probed = true
	defer func() {
		if recover() != nil {
			g.ctrl = nil
			g.available = false
			ok = false
		}
	}()
	ctrl, err := maa.NewGamepadController(nil, maa.GamepadTypeXbox360, win32.ScreencapNone)
	if err != nil || ctrl == nil {
		return false
	}
	job, err := ctrl.PostConnect()
	if err != nil || job == nil || !job.Wait().Success() {
		_ = ctrl.Destroy()
		return false
	}
	// Allow Windows PnP / UE5 XInput enumeration before sending the first input.
	time.Sleep(450 * time.Millisecond)
	g.ctrl = ctrl
	g.available = true
	return true
}

func (g *virtualGamepad) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ctrl != nil {
		_ = g.ctrl.Destroy()
		g.ctrl = nil
	}
	g.available = false
}

func (g *virtualGamepad) tapButton(btn int32, holdMs int) bool {
	if !g.ensureConnected() {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ctrl == nil {
		return false
	}
	if holdMs < 65 {
		holdMs = 65
	}
	if j, err := g.ctrl.PostKeyDown(btn); err != nil || j == nil || !j.Wait().Success() {
		return false
	}
	time.Sleep(time.Duration(holdMs) * time.Millisecond)
	if j, err := g.ctrl.PostKeyUp(btn); err == nil && j != nil {
		j.Wait()
	}
	return true
}

func (g *virtualGamepad) tapTrigger(contact int32, holdMs int) bool {
	if !g.ensureConnected() {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ctrl == nil {
		return false
	}
	if holdMs <= 0 {
		holdMs = 55
	}
	if j, err := g.ctrl.PostTouchDown(contact, 0, 0, 255); err != nil || j == nil || !j.Wait().Success() {
		return false
	}
	time.Sleep(time.Duration(holdMs) * time.Millisecond)
	if j, err := g.ctrl.PostTouchUp(contact); err == nil && j != nil {
		j.Wait()
	}
	return true
}

func (g *virtualGamepad) holdStick(contact, x, y int32, hold time.Duration, sleepFn func(time.Duration) error) bool {
	if !g.ensureConnected() {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ctrl == nil {
		return false
	}
	if j, err := g.ctrl.PostTouchDown(contact, x, y, 0); err != nil || j == nil || !j.Wait().Success() {
		return false
	}
	defer func() {
		if j, err := g.ctrl.PostTouchUp(contact); err == nil && j != nil {
			j.Wait()
		}
	}()
	if sleepFn != nil {
		_ = sleepFn(hold)
	} else {
		time.Sleep(hold)
	}
	return true
}

func (g *virtualGamepad) holdStickWithButton(contact, x, y, btn int32, hold time.Duration, btnDelay time.Duration, tapOnly bool, sleepFn func(time.Duration) error) bool {
	if !g.ensureConnected() {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ctrl == nil {
		return false
	}
	if j, err := g.ctrl.PostTouchDown(contact, x, y, 0); err != nil || j == nil || !j.Wait().Success() {
		return false
	}
	defer func() {
		if j, err := g.ctrl.PostTouchUp(contact); err == nil && j != nil {
			j.Wait()
		}
	}()
	sleep := func(d time.Duration) {
		if d <= 0 {
			return
		}
		if sleepFn != nil {
			_ = sleepFn(d)
		} else {
			time.Sleep(d)
		}
	}
	sleep(btnDelay)
	if j, err := g.ctrl.PostKeyDown(btn); err == nil && j != nil {
		j.Wait()
	}
	if tapOnly {
		sleep(75 * time.Millisecond)
		if j, err := g.ctrl.PostKeyUp(btn); err == nil && j != nil {
			j.Wait()
		}
		sleep(hold - btnDelay - 75*time.Millisecond)
		return true
	}
	defer func() {
		if j, err := g.ctrl.PostKeyUp(btn); err == nil && j != nil {
			j.Wait()
		}
	}()
	sleep(hold - btnDelay)
	return true
}
