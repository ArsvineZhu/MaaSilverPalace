//go:build windows

package platform

import (
	"encoding/binary"
	"fmt"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	audioSampleRate = 48000
	audioChannels   = 1
	audioBits       = 16
	audioRingSecs   = 4
	audioRingCap    = audioSampleRate * audioRingSecs

	vtBlob = 65

	coinitMultithreaded = 0x0

	audclntShareModeShared           = 0
	audclntStreamFlagsLoopback       = 0x00020000
	audclntStreamFlagsEventCallback  = 0x00040000
	audclntBufferFlagsSilent         = 0x00000002
	audioClientActivationProcessLoop = 1
	processLoopbackIncludeTree       = 0
)

var (
	modMmdevapi = windows.NewLazySystemDLL("mmdevapi.dll")
	modOle32    = windows.NewLazySystemDLL("ole32.dll")

	procActivateAudioInterfaceAsync = modMmdevapi.NewProc("ActivateAudioInterfaceAsync")
	procCoInitializeEx              = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize              = modOle32.NewProc("CoUninitialize")

	iidIUnknown    = windows.GUID{Data1: 0x00000000, Data2: 0x0000, Data3: 0x0000, Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	iidIAgileObj   = windows.GUID{Data1: 0x94EA2B94, Data2: 0xE9CC, Data3: 0x49E0, Data4: [8]byte{0xC0, 0xFF, 0xEE, 0x64, 0xCA, 0x8F, 0x5B, 0x90}}
	iidActHandler  = windows.GUID{Data1: 0x41D949AB, Data2: 0x9862, Data3: 0x444A, Data4: [8]byte{0x80, 0xF6, 0xC2, 0x61, 0x33, 0x4D, 0xA5, 0xEB}}
	iidAudioClient = windows.GUID{Data1: 0x1CB9AD4C, Data2: 0xDBFA, Data3: 0x4C32, Data4: [8]byte{0xB1, 0x78, 0xC2, 0xF5, 0x68, 0xA7, 0x03, 0xB2}}
	iidCaptureCli  = windows.GUID{Data1: 0xC8ADBD64, Data2: 0xE71E, Data3: 0x48A0, Data4: [8]byte{0xA4, 0xDE, 0x18, 0x5C, 0x39, 0x5C, 0xD3, 0x17}}
)

type audioClientActivationParams struct {
	ActivationType      uint32
	TargetProcessID     uint32
	ProcessLoopbackMode uint32
}

type propVariantBlob struct {
	VT        uint16
	Res1      uint16
	Res2      uint16
	Res3      uint16
	CBSize    uint32
	Pad       uint32
	PBlobData uintptr
}

type waveFormatEx struct {
	FormatTag      uint16
	Channels       uint16
	SamplesPerSec  uint32
	AvgBytesPerSec uint32
	BlockAlign     uint16
	BitsPerSample  uint16
	CBSize         uint16
}

type comObject struct {
	vtbl *[16]uintptr
}

type activateHandlerVtbl struct {
	QueryInterface    uintptr
	AddRef            uintptr
	Release           uintptr
	ActivateCompleted uintptr
}

type activateHandler struct {
	vtbl   *activateHandlerVtbl
	refCnt int32
	doneEv windows.Handle
}

var (
	handlerVtblOnce sync.Once
	handlerVtblInst activateHandlerVtbl
	handlerRegistry sync.Map // uintptr -> *activateHandler
)

func initHandlerVtbl() {
	handlerVtblOnce.Do(func() {
		handlerVtblInst = activateHandlerVtbl{
			QueryInterface: syscall.NewCallback(func(this uintptr, riid *windows.GUID, ppv *uintptr) uintptr {
				if riid == nil || ppv == nil {
					return 0x80004003 // E_POINTER
				}
				if *riid == iidIUnknown || *riid == iidIAgileObj || *riid == iidActHandler {
					*ppv = this
					if v, ok := handlerRegistry.Load(this); ok {
						atomic.AddInt32(&v.(*activateHandler).refCnt, 1)
					}
					return 0 // S_OK
				}
				*ppv = 0
				return 0x80004002 // E_NOINTERFACE
			}),
			AddRef: syscall.NewCallback(func(this uintptr) uintptr {
				if v, ok := handlerRegistry.Load(this); ok {
					return uintptr(atomic.AddInt32(&v.(*activateHandler).refCnt, 1))
				}
				return 1
			}),
			Release: syscall.NewCallback(func(this uintptr) uintptr {
				if v, ok := handlerRegistry.Load(this); ok {
					return uintptr(atomic.AddInt32(&v.(*activateHandler).refCnt, -1))
				}
				return 0
			}),
			ActivateCompleted: syscall.NewCallback(func(this uintptr, _ uintptr) uintptr {
				if v, ok := handlerRegistry.Load(this); ok {
					_ = windows.SetEvent(v.(*activateHandler).doneEv)
				}
				return 0 // S_OK
			}),
		}
	})
}

func comRelease(obj unsafe.Pointer) {
	if obj == nil {
		return
	}
	co := (*comObject)(obj)
	_, _, _ = syscall.SyscallN(co.vtbl[2], uintptr(obj))
}

// FindWindowPID 查询匹配窗口所属的进程 PID，供 WASAPI 进程音频回环采集使用。
func FindWindowPID(classRe, titleRe string) (uint32, bool) {
	win, ok := FindMatchingWindow(classRe, titleRe)
	if !ok || win.HWND == 0 {
		return 0, false
	}
	var pid uint32
	_, _, _ = procGetWindowThreadProcessId.Call(win.HWND, uintptr(unsafe.Pointer(&pid)))
	return pid, pid != 0
}

// ProcessAudioTap 通过 Windows 10/11 WASAPI Process Loopback 按目标游戏进程 PID 定向录制音频流
// （零麦克风占用、不触发蓝牙耳机 HFP 降质），同时维护 4 秒单声道 48kHz 环形缓冲供实时战斗声学检测读取。
type ProcessAudioTap struct {
	pid      uint32
	stopCh   chan struct{}
	doneCh   chan struct{}
	closeOne sync.Once

	mu       sync.Mutex
	ring     []float32
	writePos int
	total    int64
	wavPCM   []int16
	recWAV   bool
}

// StartProcessAudioTap 启动针对指定进程树 PID 的 WASAPI 回环采集。
func StartProcessAudioTap(pid uint32) (*ProcessAudioTap, error) {
	if pid == 0 {
		return nil, fmt.Errorf("process audio tap requires non-zero PID")
	}
	tap := &ProcessAudioTap{
		pid:    pid,
		stopCh: make(chan struct{}),
		doneCh: make(chan struct{}),
		ring:   make([]float32, audioRingCap),
	}
	readyCh := make(chan error, 1)
	go tap.runLoop(readyCh)
	if err := <-readyCh; err != nil {
		return nil, err
	}
	return tap, nil
}

func (t *ProcessAudioTap) SampleRate() int { return audioSampleRate }

// TotalSamples 返回自启动以来累计采集的单声道采样点数。
func (t *ProcessAudioTap) TotalSamples() int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.total
}

// SnapshotRecent 拷贝最近 len(dst) 个单声道归一化样本（[-1,1]，按时间先后排列），返回实际拷贝数与当前总采样序号。
func (t *ProcessAudioTap) SnapshotRecent(dst []float32) (int, int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	avail := int(min(t.total, int64(len(t.ring))))
	n := min(len(dst), avail)
	if n <= 0 {
		return 0, t.total
	}
	start := (t.writePos - n + len(t.ring)) % len(t.ring)
	if start+n <= len(t.ring) {
		copy(dst[:n], t.ring[start:start+n])
	} else {
		first := len(t.ring) - start
		copy(dst[:first], t.ring[start:])
		copy(dst[first:n], t.ring[:n-first])
	}
	return n, t.total
}

// BeginRecording 开启内存 PCM 录制，结束后调用 SaveWAV 导出 48kHz 16-bit 单声道 WAV。
func (t *ProcessAudioTap) BeginRecording() {
	t.mu.Lock()
	t.wavPCM = t.wavPCM[:0]
	t.recWAV = true
	t.mu.Unlock()
}

// SaveWAV 停止录制并将采集的进程音频保存为标准 16-bit PCM WAV 文件。
func (t *ProcessAudioTap) SaveWAV(path string) (int, error) {
	t.mu.Lock()
	t.recWAV = false
	pcm := make([]int16, len(t.wavPCM))
	copy(pcm, t.wavPCM)
	t.wavPCM = nil
	t.mu.Unlock()
	if err := WriteMonoWAV16(path, audioSampleRate, pcm); err != nil {
		return 0, err
	}
	return len(pcm), nil
}

func (t *ProcessAudioTap) Close() {
	t.closeOne.Do(func() {
		close(t.stopCh)
		<-t.doneCh
	})
}

func (t *ProcessAudioTap) runLoop(readyCh chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(t.doneCh)

	hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded)
	if hr == 0 || hr == 1 {
		defer func() { _, _, _ = procCoUninitialize.Call() }()
	}

	audioClient, err := activateProcessLoopbackClient(t.pid)
	if err != nil {
		readyCh <- err
		return
	}
	defer comRelease(audioClient)

	sampleEv, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		readyCh <- fmt.Errorf("CreateEvent: %w", err)
		return
	}
	defer func() { _ = windows.CloseHandle(sampleEv) }()

	wfx := waveFormatEx{
		FormatTag:      1, // WAVE_FORMAT_PCM
		Channels:       audioChannels,
		SamplesPerSec:  audioSampleRate,
		BitsPerSample:  audioBits,
		BlockAlign:     audioChannels * audioBits / 8,
		AvgBytesPerSec: audioSampleRate * audioChannels * audioBits / 8,
	}
	ac := (*comObject)(audioClient)
	// IAudioClient::Initialize (vtable[3]) — 20ms buffer (200000 * 100ns)
	hr, _, _ = syscall.SyscallN(
		ac.vtbl[3], uintptr(audioClient),
		audclntShareModeShared,
		audclntStreamFlagsLoopback|audclntStreamFlagsEventCallback,
		200000, 0,
		uintptr(unsafe.Pointer(&wfx)), 0,
	)
	if int32(hr) < 0 {
		readyCh <- fmt.Errorf("IAudioClient::Initialize failed: 0x%08x", uint32(hr))
		return
	}
	// IAudioClient::SetEventHandle (vtable[13])
	hr, _, _ = syscall.SyscallN(ac.vtbl[13], uintptr(audioClient), uintptr(sampleEv))
	if int32(hr) < 0 {
		readyCh <- fmt.Errorf("IAudioClient::SetEventHandle failed: 0x%08x", uint32(hr))
		return
	}
	// IAudioClient::GetService(IID_IAudioCaptureClient) (vtable[14])
	var capClient unsafe.Pointer
	hr, _, _ = syscall.SyscallN(ac.vtbl[14], uintptr(audioClient), uintptr(unsafe.Pointer(&iidCaptureCli)), uintptr(unsafe.Pointer(&capClient)))
	if int32(hr) < 0 || capClient == nil {
		readyCh <- fmt.Errorf("IAudioClient::GetService(IAudioCaptureClient) failed: 0x%08x", uint32(hr))
		return
	}
	defer comRelease(capClient)

	// IAudioClient::Start (vtable[10])
	hr, _, _ = syscall.SyscallN(ac.vtbl[10], uintptr(audioClient))
	if int32(hr) < 0 {
		readyCh <- fmt.Errorf("IAudioClient::Start failed: 0x%08x", uint32(hr))
		return
	}
	defer func() {
		_, _, _ = syscall.SyscallN(ac.vtbl[11], uintptr(audioClient)) // Stop
	}()

	readyCh <- nil
	cc := (*comObject)(capClient)
	for {
		select {
		case <-t.stopCh:
			return
		default:
		}
		_, _ = windows.WaitForSingleObject(sampleEv, 25)
		t.drainPackets(capClient, cc)
	}
}

func (t *ProcessAudioTap) drainPackets(capClient unsafe.Pointer, cc *comObject) {
	for {
		var packetFrames uint32
		hr, _, _ := syscall.SyscallN(cc.vtbl[5], uintptr(capClient), uintptr(unsafe.Pointer(&packetFrames)))
		if int32(hr) < 0 || packetFrames == 0 {
			return
		}
		var dataPtr unsafe.Pointer
		var numFrames, flags uint32
		var devPos, qpcPos uint64
		hr, _, _ = syscall.SyscallN(
			cc.vtbl[3], uintptr(capClient),
			uintptr(unsafe.Pointer(&dataPtr)),
			uintptr(unsafe.Pointer(&numFrames)),
			uintptr(unsafe.Pointer(&flags)),
			uintptr(unsafe.Pointer(&devPos)),
			uintptr(unsafe.Pointer(&qpcPos)),
		)
		if int32(hr) < 0 {
			return
		}
		if numFrames > 0 {
			t.appendFrames(dataPtr, int(numFrames), flags&audclntBufferFlagsSilent != 0)
		}
		_, _, _ = syscall.SyscallN(cc.vtbl[4], uintptr(capClient), uintptr(numFrames))
	}
}

func (t *ProcessAudioTap) appendFrames(dataPtr unsafe.Pointer, n int, silent bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if silent || dataPtr == nil {
		for range n {
			t.ring[t.writePos] = 0
			t.writePos = (t.writePos + 1) % len(t.ring)
			if t.recWAV {
				t.wavPCM = append(t.wavPCM, 0)
			}
		}
		t.total += int64(n)
		return
	}
	samples := unsafe.Slice((*int16)(dataPtr), n)
	const inv32768 = float32(1.0 / 32768.0)
	for _, s := range samples {
		t.ring[t.writePos] = float32(s) * inv32768
		t.writePos = (t.writePos + 1) % len(t.ring)
	}
	if t.recWAV {
		t.wavPCM = append(t.wavPCM, samples...)
	}
	t.total += int64(n)
}

func activateProcessLoopbackClient(pid uint32) (unsafe.Pointer, error) {
	initHandlerVtbl()
	doneEv, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, fmt.Errorf("CreateEvent: %w", err)
	}
	defer func() { _ = windows.CloseHandle(doneEv) }()

	handler := &activateHandler{vtbl: &handlerVtblInst, refCnt: 1, doneEv: doneEv}
	hPtr := uintptr(unsafe.Pointer(handler))
	handlerRegistry.Store(hPtr, handler)
	defer handlerRegistry.Delete(hPtr)

	actParams := audioClientActivationParams{
		ActivationType:      audioClientActivationProcessLoop,
		TargetProcessID:     pid,
		ProcessLoopbackMode: processLoopbackIncludeTree,
	}
	pv := propVariantBlob{
		VT:        vtBlob,
		CBSize:    uint32(unsafe.Sizeof(actParams)),
		PBlobData: uintptr(unsafe.Pointer(&actParams)),
	}
	devID, err := windows.UTF16PtrFromString(`VAD\Process_Loopback`)
	if err != nil {
		return nil, err
	}
	var asyncOp unsafe.Pointer
	hr, _, _ := procActivateAudioInterfaceAsync.Call(
		uintptr(unsafe.Pointer(devID)),
		uintptr(unsafe.Pointer(&iidAudioClient)),
		uintptr(unsafe.Pointer(&pv)),
		hPtr,
		uintptr(unsafe.Pointer(&asyncOp)),
	)
	if int32(hr) < 0 || asyncOp == nil {
		return nil, fmt.Errorf("ActivateAudioInterfaceAsync failed: 0x%08x", uint32(hr))
	}
	defer comRelease(asyncOp)

	waitRes, err := windows.WaitForSingleObject(doneEv, 3000)
	if err != nil || waitRes != windows.WAIT_OBJECT_0 {
		return nil, fmt.Errorf("ActivateAudioInterfaceAsync wait failed: res=%d err=%w", waitRes, err)
	}
	var activateHR int32
	var activated unsafe.Pointer
	opObj := (*comObject)(asyncOp)
	hr, _, _ = syscall.SyscallN(opObj.vtbl[3], uintptr(asyncOp), uintptr(unsafe.Pointer(&activateHR)), uintptr(unsafe.Pointer(&activated)))
	runtime.KeepAlive(actParams)
	runtime.KeepAlive(pv)
	runtime.KeepAlive(handler)
	if int32(hr) < 0 || activateHR < 0 || activated == nil {
		return nil, fmt.Errorf("GetActivateResult failed: hr=0x%08x activateHR=0x%08x", uint32(hr), uint32(activateHR))
	}
	return activated, nil
}

// WriteMonoWAV16 将单声道 16-bit PCM 样本写入标准 RIFF WAV 文件。
func WriteMonoWAV16(path string, sampleRate int, pcm []int16) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	dataBytes := uint32(len(pcm) * 2)
	var hdr [44]byte
	copy(hdr[0:4], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:8], 36+dataBytes)
	copy(hdr[8:12], "WAVE")
	copy(hdr[12:16], "fmt ")
	binary.LittleEndian.PutUint32(hdr[16:20], 16)
	binary.LittleEndian.PutUint16(hdr[20:22], 1)
	binary.LittleEndian.PutUint16(hdr[22:24], 1)
	binary.LittleEndian.PutUint32(hdr[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(hdr[28:32], uint32(sampleRate*2))
	binary.LittleEndian.PutUint16(hdr[32:34], 2)
	binary.LittleEndian.PutUint16(hdr[34:36], 16)
	copy(hdr[36:40], "data")
	binary.LittleEndian.PutUint32(hdr[40:44], dataBytes)
	if _, err := f.Write(hdr[:]); err != nil {
		return err
	}
	buf := make([]byte, len(pcm)*2)
	for i, s := range pcm {
		binary.LittleEndian.PutUint16(buf[i*2:i*2+2], uint16(s))
	}
	_, err = f.Write(buf)
	return err
}

// SleepMS 仅用于跨平台编译占位；时间相关工具已就绪。
var _ = time.Millisecond
