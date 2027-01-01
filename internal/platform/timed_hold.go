package platform

import "time"

// TimedKeyHold releases the key even when the caller is busy processing a frame.
type TimedKeyHold struct {
	timer *time.Timer
	done  chan struct{}
	bus   *InputBus
	sess  *Session
	vk    int
	err   error
}

func (b *InputBus) BeginTimedHold(sess *Session, vk int, limit time.Duration) (*TimedKeyHold, error) {
	if err := b.BeginHoldKey(sess, vk); err != nil {
		return nil, err
	}
	hold := &TimedKeyHold{done: make(chan struct{}), bus: b, sess: sess, vk: vk}
	hold.timer = time.AfterFunc(limit, func() {
		hold.err = b.EndHoldKey(sess, vk)
		close(hold.done)
	})
	return hold, nil
}

func (h *TimedKeyHold) Expired() bool {
	select {
	case <-h.done:
		return true
	default:
		return false
	}
}

// End waits for an already-running timeout callback before returning.
func (h *TimedKeyHold) End() error {
	if h.timer.Stop() {
		h.err = h.bus.EndHoldKey(h.sess, h.vk)
		close(h.done)
	} else {
		<-h.done
	}
	return h.err
}
