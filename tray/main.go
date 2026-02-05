package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/getlantern/systray"
)

// ---------------------------------------------------------------------------
// Menu handles
// ---------------------------------------------------------------------------

var (
	mStatus    *systray.MenuItem
	mFront     *systray.MenuItem
	mBack      *systray.MenuItem
	mStartStop *systray.MenuItem
	mAutoStart *systray.MenuItem
	mFFplay    *systray.MenuItem
	mQuit      *systray.MenuItem
)

// ---------------------------------------------------------------------------
// State
// ---------------------------------------------------------------------------

var connState = struct {
	mu         sync.Mutex
	connected  bool
	debouncing bool
}{}

var daemonState = struct {
	mu  sync.Mutex
	cmd *exec.Cmd
}{}

var ffplayState = struct {
	mu  sync.Mutex
	cmd *exec.Cmd
}{}

var cameraState = struct {
	mu     sync.Mutex
	active string // "front" or "back"
}{}

// ---------------------------------------------------------------------------
// Entry point
// ---------------------------------------------------------------------------

func main() {
	if anotherInstanceRunning() {
		fmt.Fprintln(os.Stderr, "phonecam-tray: already running")
		os.Exit(1)
	}
	systray.Run(onReady, onExit)
}

func anotherInstanceRunning() bool {
	out, err := exec.Command("pgrep", "-x", "phonecam-tray").Output()
	if err != nil {
		return false
	}
	ownPID := strconv.Itoa(os.Getpid())
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line != "" && line != ownPID {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// systray callbacks
// ---------------------------------------------------------------------------

func onReady() {
	systray.SetIcon(iconDisconnected())
	systray.SetTooltip("PhoneCam — USB webcam bridge")

	mTitle := systray.AddMenuItem("PhoneCam", "")
	mTitle.Disable()
	systray.AddSeparator()

	mStatus = systray.AddMenuItem("○ Disconnected", "")
	mStatus.Disable()
	systray.AddSeparator()

	mBack  = systray.AddMenuItem("📷  Back Camera", "Switch to back camera")
	mFront = systray.AddMenuItem("📷  Front Camera  ✓", "Switch to front camera")
	systray.AddSeparator()

	mStartStop = systray.AddMenuItem("▶  Start Daemon", "Start the PhoneCam daemon")
	mAutoStart = systray.AddMenuItemCheckbox("⚡  Auto-start with phone",
		"Start the daemon automatically when the PhoneCam app is open on a connected phone", true)
	mFFplay    = systray.AddMenuItem("📺  Open in ffplay", "Open video feed in ffplay")
	systray.AddSeparator()

	mQuit = systray.AddMenuItem("✕  Quit", "Quit PhoneCam")

	mFront.Disable()
	mBack.Disable()

	// Default active camera
	cameraState.active = "front"

	go pollStatus()
	go handleClicks()
	go autoStartWatcher()
}

func onExit() {
	daemonState.mu.Lock()
	stopDaemonLocked()
	daemonState.mu.Unlock()

	ffplayState.mu.Lock()
	killFFplayLocked()
	ffplayState.mu.Unlock()
}

// ---------------------------------------------------------------------------
// Click handler
// ---------------------------------------------------------------------------

func handleClicks() {
	for {
		select {
		case <-mFront.ClickedCh:
			handleCameraSwitch("front")

		case <-mBack.ClickedCh:
			handleCameraSwitch("back")

		case <-mStartStop.ClickedCh:
			// A manual start/stop overrides auto-start for this app-open session, so the
			// watcher won't immediately undo what the user just did.
			markUserOverride()

			daemonState.mu.Lock()
			running := daemonState.cmd != nil
			daemonState.mu.Unlock()

			if running {
				stopDaemonAndUpdateUI()
			} else {
				startDaemonAndUpdateUI()
			}

		case <-mAutoStart.ClickedCh:
			if mAutoStart.Checked() {
				mAutoStart.Uncheck()
				setAutoStartEnabled(false)
			} else {
				mAutoStart.Check()
				setAutoStartEnabled(true)
			}

		case <-mFFplay.ClickedCh:
			launchFFplay()

		case <-mQuit.ClickedCh:
			systray.Quit()
			return
		}
	}
}

// ---------------------------------------------------------------------------
// Camera switching
// ---------------------------------------------------------------------------

func handleCameraSwitch(face string) {
	if err := sendCommand(face); err != nil {
		fmt.Fprintf(os.Stderr, "sendCommand(%s): %v\n", face, err)
		return
	}

	// Update checkmark
	cameraState.mu.Lock()
	cameraState.active = face
	cameraState.mu.Unlock()
	updateCameraMenuItems(face)

	// Arm debounce — stream will drop for ~500ms during switch
	connState.mu.Lock()
	connState.debouncing = true
	connState.mu.Unlock()

	go func() {
		time.Sleep(1 * time.Second)
		connState.mu.Lock()
		connState.debouncing = false
		connState.mu.Unlock()
	}()
}

func updateCameraMenuItems(face string) {
	if face == "front" {
		mFront.SetTitle("📷  Front Camera  ✓")
		mBack.SetTitle("📷  Back Camera")
	} else {
		mBack.SetTitle("📷  Back Camera  ✓")
		mFront.SetTitle("📷  Front Camera")
	}
}

func sendCommand(cmd string) error {
	conn, err := net.DialTimeout("tcp", "127.0.0.1:8889", time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	_, err = fmt.Fprintf(conn, "%s\n", cmd)
	return err
}

// ---------------------------------------------------------------------------
// ffplay
// ---------------------------------------------------------------------------

func launchFFplay() {
	// Kill existing instance first
	ffplayState.mu.Lock()
	killFFplayLocked()
	ffplayState.mu.Unlock()

	cmd := exec.Command("ffplay", "-fflags", "nobuffer", "-flags", "low_delay",
		"-framedrop", "/dev/video10")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "ffplay:", err)
		return
	}

	ffplayState.mu.Lock()
	ffplayState.cmd = cmd
	ffplayState.mu.Unlock()

	// Reap when ffplay window is closed
	go func() {
		_ = cmd.Wait()
		ffplayState.mu.Lock()
		if ffplayState.cmd == cmd {
			ffplayState.cmd = nil
		}
		ffplayState.mu.Unlock()
	}()
}

// must be called with ffplayState.mu held
func killFFplayLocked() {
	if ffplayState.cmd != nil {
		_ = ffplayState.cmd.Process.Kill()
		ffplayState.cmd = nil
	}
}

// ---------------------------------------------------------------------------
// Daemon lifecycle
// ---------------------------------------------------------------------------

func daemonBin() string {
	exe, err := os.Executable()
	if err != nil {
		return "../daemon/phonecamd"
	}
	return filepath.Join(filepath.Dir(exe), "..", "daemon", "phonecamd")
}

func startDaemon() error {
	if _, err := os.Stat("/dev/video10"); os.IsNotExist(err) {
		return fmt.Errorf("/dev/video10 not found — is v4l2loopback loaded?")
	}

	for _, port := range []string{"8888", "8889"} {
		out, err := exec.Command("adb", "forward", "tcp:"+port, "tcp:"+port).CombinedOutput()
		if err != nil {
			fmt.Fprintf(os.Stderr, "adb forward %s: %v — %s\n", port, err, out)
		}
	}

	cmd := exec.Command(daemonBin())
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("exec %s: %w", daemonBin(), err)
	}

	daemonState.mu.Lock()
	daemonState.cmd = cmd
	daemonState.mu.Unlock()

	go func() {
		_ = cmd.Wait()
		daemonState.mu.Lock()
		if daemonState.cmd == cmd {
			daemonState.cmd = nil
		}
		daemonState.mu.Unlock()
		mStartStop.SetTitle("▶  Start Daemon")
	}()

	return nil
}

// must be called with daemonState.mu held
func stopDaemonLocked() {
	if daemonState.cmd != nil {
		_ = daemonState.cmd.Process.Kill()
		daemonState.cmd = nil
	}
}

// ---------------------------------------------------------------------------
// Connection polling
// ---------------------------------------------------------------------------

func pollStatus() {
	for {
		connected := checkConnection()

		connState.mu.Lock()
		// During debounce window, ignore a disconnect — it's just the camera switching
		if connState.debouncing && !connected {
			connState.mu.Unlock()
			time.Sleep(2 * time.Second)
			continue
		}
		changed := connected != connState.connected
		connState.connected = connected
		connState.mu.Unlock()

		if changed {
			applyConnectionState(connected)
		}

		time.Sleep(2 * time.Second)
	}
}

func checkConnection() bool {
	conn, err := net.DialTimeout("tcp", "127.0.0.1:8888", 500*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func applyConnectionState(connected bool) {
	if connected {
		mStatus.SetTitle("● Connected")
		systray.SetIcon(iconConnected())
		// Restore checkmark for whichever camera is active
		cameraState.mu.Lock()
		face := cameraState.active
		cameraState.mu.Unlock()
		updateCameraMenuItems(face)
		mFront.Enable()
		mBack.Enable()
	} else {
		mStatus.SetTitle("○ Disconnected")
		systray.SetIcon(iconDisconnected())
		mFront.Disable()
		mBack.Disable()
	}
}

// ---------------------------------------------------------------------------
// Icons
// ---------------------------------------------------------------------------

var (
	_iconConnected    []byte
	_iconDisconnected []byte
	_iconOnce         sync.Once
)

func initIcons() {
	_iconOnce.Do(func() {
		_iconConnected    = makeCameraIcon(72, 200, 80, 255)
		_iconDisconnected = makeCameraIcon(140, 140, 140, 180)
	})
}

func iconConnected() []byte    { initIcons(); return _iconConnected }
func iconDisconnected() []byte { initIcons(); return _iconDisconnected }

func makeCameraIcon(r, g, b, a uint8) []byte {
	const size = 22
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.Draw(img, img.Bounds(), image.Transparent, image.Point{}, draw.Src)

	fg   := color.NRGBA{R: r, G: g, B: b, A: a}
	hole := color.NRGBA{}

	for y := 6; y <= 17; y++ {
		for x := 1; x <= 20; x++ {
			img.SetNRGBA(x, y, fg)
		}
	}
	for y := 3; y <= 6; y++ {
		for x := 7; x <= 14; x++ {
			img.SetNRGBA(x, y, fg)
		}
	}

	cx, cy := 11.0, 12.0
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx := float64(x) - cx + 0.5
			dy := float64(y) - cy + 0.5
			d2 := dx*dx + dy*dy
			if d2 <= 4.0*4.0 {
				img.SetNRGBA(x, y, fg)
			}
			if d2 <= 2.5*2.5 {
				img.SetNRGBA(x, y, hole)
			}
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}# updated
# tray icon fix
# menu items
# status tooltip
# cleanup
# wayland fix
# xwayland fallback
# mode display
# status update fix
# cleanup
