//go:build windows

package browser

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32DLL              = windows.NewLazySystemDLL("shell32.dll")
	procShellNotifyIconW    = shell32DLL.NewProc("Shell_NotifyIconW")
	winmmDLL                = windows.NewLazySystemDLL("winmm.dll")
	procPlaySoundW          = winmmDLL.NewProc("PlaySoundW")
	procMessageBeep         = user32DLL.NewProc("MessageBeep")
	procIsIconic            = user32DLL.NewProc("IsIconic")
	procShowWindow          = user32DLL.NewProc("ShowWindow")
	procSetForegroundWindow = user32DLL.NewProc("SetForegroundWindow")
	procBringWindowToTop    = user32DLL.NewProc("BringWindowToTop")
)

const (
	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifIcon = 0x00000002
	nifTip  = 0x00000004
	nifInfo = 0x00000010

	niifInfo    = 0x00000001
	niifNoSound = 0x00000010

	swRestore = 9

	swpNoSize     = 0x0001
	swpShowWindow = 0x0040

	sndMemory = 0x00000004
	sndAsync  = 0x00000001
	mbIconOK  = 0x00000040

	trayIconID = 1001
)

// notifyIconDataW matches Win32 NOTIFYICONDATAW (Vista+ layout).
type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     uintptr
}

var (
	trayMu    sync.Mutex
	traySeq   uint64
	trayAdded bool

	chimeOnce sync.Once
	chimeWAV  []byte
)

// buildLoudChimeWAV synthesizes a crisp, loud 3-note ascending bell chime (A5 -> C#6 -> E6)
// as an in-memory 44.1kHz 16-bit PCM WAV so playback is loud and independent of quiet Windows sound schemes.
func buildLoudChimeWAV() []byte {
	const sampleRate = 44100
	const totalDur = 0.78
	numSamples := int(sampleRate * totalDur)

	type note struct {
		freq  float64
		start float64
		dur   float64
		amp   float64
	}
	notes := []note{
		{freq: 880.00, start: 0.00, dur: 0.24, amp: 0.88},  // A5
		{freq: 1108.73, start: 0.14, dur: 0.26, amp: 0.90}, // C#6
		{freq: 1318.51, start: 0.28, dur: 0.50, amp: 0.95}, // E6
	}

	pcm := make([]int16, numSamples)
	for i := 0; i < numSamples; i++ {
		t := float64(i) / float64(sampleRate)
		var mix float64
		for _, n := range notes {
			dt := t - n.start
			if dt < 0 || dt > n.dur {
				continue
			}
			// Fast 4ms attack + smooth exponential bell decay
			env := 1.0
			if dt < 0.004 {
				env = dt / 0.004
			}
			env *= math.Exp(-dt * 6.5)
			// Fundamental + 2nd & 3rd harmonics for bright, clear projection
			w := 2.0 * math.Pi * n.freq * dt
			wave := math.Sin(w) + 0.35*math.Sin(2.0*w) + 0.15*math.Sin(3.0*w)
			mix += (wave / 1.5) * env * n.amp
		}
		if mix > 0.96 {
			mix = 0.96
		} else if mix < -0.96 {
			mix = -0.96
		}
		pcm[i] = int16(math.Round(mix * 32767.0))
	}

	dataSize := uint32(numSamples * 2)
	var buf bytes.Buffer
	buf.Grow(44 + int(dataSize))
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))           // PCM chunk size
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))            // AudioFormat = PCM
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))            // Channels = Mono
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))   // SampleRate
	_ = binary.Write(&buf, binary.LittleEndian, uint32(sampleRate*2)) // ByteRate
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))            // BlockAlign
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))           // BitsPerSample
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, dataSize)
	for _, s := range pcm {
		_ = binary.Write(&buf, binary.LittleEndian, s)
	}
	return buf.Bytes()
}

func playNotificationSound() {
	chimeOnce.Do(func() {
		chimeWAV = buildLoudChimeWAV()
	})
	if len(chimeWAV) > 44 {
		ret, _, _ := procPlaySoundW.Call(uintptr(unsafe.Pointer(&chimeWAV[0])), 0, sndMemory|sndAsync)
		if ret != 0 {
			return
		}
	}
	_, _, _ = procMessageBeep.Call(mbIconOK)
}

func copyUTF16(dst []uint16, s string) {
	if len(dst) == 0 {
		return
	}
	encoded := utf16.Encode([]rune(s))
	maxLen := len(dst) - 1
	if len(encoded) > maxLen {
		encoded = encoded[:maxLen]
	}
	copy(dst, encoded)
	dst[len(encoded)] = 0
}

func loadAppIconHandle() uintptr {
	hInst, _, _ := procGetModuleH.Call(0)
	if hInst == 0 {
		return 0
	}
	for id := uintptr(1); id <= 10; id++ {
		if h, _, _ := procLoadImageW.Call(hInst, id, imageIcon, 32, 32, lrShared); h != 0 {
			return h
		}
	}
	return 0
}

func bringWindowToFront(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swRestore)
	}
	// Briefly toggle HWND_TOPMOST -> HWND_NOTOPMOST so Windows lifts the window above other apps
	// without keeping it permanently pinned on top afterward.
	hwndTopMost := ^uintptr(0)   // (HWND)-1
	hwndNoTopMost := ^uintptr(1) // (HWND)-2
	_, _, _ = procSetWindowPos.Call(hwnd, hwndTopMost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow)
	_, _, _ = procSetWindowPos.Call(hwnd, hwndNoTopMost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow)
	_, _, _ = procBringWindowToTop.Call(hwnd)
	_, _, _ = procSetForegroundWindow.Call(hwnd)
}

func showWindowsToast(hwnd uintptr, title, message string, withSound bool) {
	if hwnd == 0 {
		return
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = trayIconID
	nid.UFlags = nifIcon | nifTip | nifInfo
	nid.HIcon = loadAppIconHandle()
	copyUTF16(nid.SzTip[:], "GBF Auto Runner")
	copyUTF16(nid.SzInfoTitle[:], title)
	copyUTF16(nid.SzInfo[:], message)
	nid.DwInfoFlags = niifInfo
	if !withSound {
		nid.DwInfoFlags |= niifNoSound
	}

	trayMu.Lock()
	traySeq++
	mySeq := traySeq
	op := uintptr(nimAdd)
	if trayAdded {
		op = uintptr(nimModify)
	}
	ret, _, _ := procShellNotifyIconW.Call(op, uintptr(unsafe.Pointer(&nid)))
	if ret != 0 {
		trayAdded = true
	} else if op == nimModify {
		// Fallback to NIM_ADD if Explorer restarted and cleared the tray icon.
		if ret2, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid))); ret2 != 0 {
			trayAdded = true
		}
	}
	trayMu.Unlock()

	// Clean up the temporary tray icon after the notification banner has been delivered.
	go func(seq uint64, targetHWND uintptr) {
		time.Sleep(12 * time.Second)
		trayMu.Lock()
		defer trayMu.Unlock()
		if traySeq != seq || !trayAdded {
			return
		}
		var del notifyIconDataW
		del.CbSize = uint32(unsafe.Sizeof(del))
		del.HWnd = targetHWND
		del.UID = trayIconID
		_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&del)))
		trayAdded = false
	}(mySeq, hwnd)
}

// NotifyScriptDone triggers configured completion alerts (sound, Windows notification, bring-to-front).
func (h *Host) NotifyScriptDone(title, message string) {
	if h == nil || h.uiSettings == nil {
		return
	}
	s := h.uiSettings.Get()
	if !s.NotifyEnabled {
		return
	}
	h.triggerNotification(title, message, s.NotifySound, s.NotifyToast, s.NotifyBringFront)
}

// TestNotification previews the currently saved notification options using the latest
// run's success/failure stats (or a sample stats breakdown if no run has occurred yet).
func (h *Host) TestNotification() {
	if h == nil || h.uiSettings == nil {
		return
	}
	s := h.uiSettings.Get()
	msg := h.buildLatestStatsMessage()
	h.triggerNotification("GBF 脚本统计通知", msg, s.NotifySound, s.NotifyToast, s.NotifyBringFront)
}

func (h *Host) buildLatestStatsMessage() string {
	if h.planCtrl != nil {
		if raw, err := h.planCtrl.StatusJSON(); err == nil && raw != "" {
			var st struct {
				Summaries []struct {
					Name      string `json:"name"`
					Succeeded int    `json:"succeeded"`
					Failed    int    `json:"failed"`
					Status    string `json:"status"`
				} `json:"summaries"`
			}
			if json.Unmarshal([]byte(raw), &st) == nil && len(st.Summaries) > 0 {
				totalOK, totalFail := 0, 0
				for _, item := range st.Summaries {
					totalOK += item.Succeeded
					totalFail += item.Failed
				}
				var lines []string
				lines = append(lines, fmt.Sprintf("总计：成功 %d 轮，失败 %d 轮", totalOK, totalFail))
				for i, item := range st.Summaries {
					if i >= 4 {
						lines = append(lines, fmt.Sprintf("…等共 %d 项任务", len(st.Summaries)))
						break
					}
					lines = append(lines, fmt.Sprintf("• %s：成功 %d / 失败 %d（%s）", item.Name, item.Succeeded, item.Failed, item.Status))
				}
				return strings.Join(lines, "\n")
			}
		}
	}
	return "总计：成功 5 轮，失败 1 轮\n• 示例任务A：成功 3 / 失败 0（全部成功）\n• 示例任务B：成功 2 / 失败 1（失败 1 次）"
}

func (h *Host) triggerNotification(title, message string, sound, toast, bringFront bool) {
	if sound {
		go playNotificationSound()
	}
	if h.wv == nil || (!toast && !bringFront) {
		return
	}
	h.wv.Dispatch(func() {
		hwnd := uintptr(h.wv.Window())
		if hwnd == 0 {
			return
		}
		if toast {
			// Pass withSound=false when sound was already played explicitly via PlaySoundW so it doesn't double-chime.
			showWindowsToast(hwnd, title, message, false)
		}
		if bringFront {
			bringWindowToFront(hwnd)
		}
	})
}
