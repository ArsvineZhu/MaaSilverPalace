//go:build !windows

package platform

import "fmt"

// FindWindowPID 在非 Windows 平台返回未找到。
func FindWindowPID(_, _ string) (uint32, bool) { return 0, false }

// ProcessAudioTap 在非 Windows 平台提供空实现占位。
type ProcessAudioTap struct{}

func StartProcessAudioTap(_ uint32) (*ProcessAudioTap, error) {
	return nil, fmt.Errorf("WASAPI process loopback audio tap is only supported on Windows")
}

func (t *ProcessAudioTap) SampleRate() int                         { return 48000 }
func (t *ProcessAudioTap) TotalSamples() int64                     { return 0 }
func (t *ProcessAudioTap) SnapshotRecent(_ []float32) (int, int64) { return 0, 0 }
func (t *ProcessAudioTap) BeginRecording()                         {}
func (t *ProcessAudioTap) SaveWAV(_ string) (int, error)           { return 0, nil }
func (t *ProcessAudioTap) Close()                                  {}

func WriteMonoWAV16(_ string, _ int, _ []int16) error { return nil }
