package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// androidPackage is the PhoneCam app's process name (== its package id). Its presence in
// `adb shell pidof` is our intent signal: the user opened the app to use it as a webcam.
// Charging or file-transfer never starts the app, so they never trigger auto-start.
const androidPackage = "com.phonecam"

var autoState = struct {
	mu       sync.Mutex
	enabled  bool
	override bool // user manually started/stopped during the current app-open session
	lastApp  bool // last observed "device present AND app running" state
}{enabled: true}

func setAutoStartEnabled(v bool) {
	autoState.mu.Lock()
	autoState.enabled = v
	autoState.mu.Unlock()
}

// markUserOverride records a manual Start/Stop so the watcher won't immediately undo it.
// The override is cleared automatically the next time the app is (re)opened.
func markUserOverride() {
	autoState.mu.Lock()
	autoState.override = true
	autoState.mu.Unlock()
}

// autoStartWatcher reconciles the daemon's running state with intent: daemon should run
// exactly when a phone is connected AND the PhoneCam app is open — unless the user has
// manually overridden this session, or auto-start is disabled.
func autoStartWatcher() {
	for {
		time.Sleep(2 * time.Second)

		appUp := deviceReady() && appRunning()

		autoState.mu.Lock()
		// A fresh app-open clears a manual override from the previous session.
		if appUp && !autoState.lastApp {
			autoState.override = false
		}
		autoState.lastApp = appUp
		enabled := autoState.enabled
		override := autoState.override
		autoState.mu.Unlock()

		if !enabled || override {
			continue
		}

		daemonState.mu.Lock()
		running := daemonState.cmd != nil
		daemonState.mu.Unlock()

		switch {
		case appUp && !running:
			startDaemonAndUpdateUI()
		case !appUp && running:
			stopDaemonAndUpdateUI()
		}
	}
}

// deviceReady reports whether at least one authorized device is attached (status "device").
// "unauthorized" / "offline" devices — e.g. a phone whose RSA prompt hasn't been accepted —
// do not count.
func deviceReady() bool {
	out, err := exec.Command("adb", "devices").Output()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of devices") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == "device" {
			return true
		}
	}
	return false
}

// appRunning reports whether the PhoneCam app process is alive on the device. The foreground
// camera service keeps the process alive even when the activity is backgrounded, so streaming
// continues until the user actually kills the app (or unplugs).
func appRunning() bool {
	out, err := exec.Command("adb", "shell", "pidof", androidPackage).Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) != ""
}

// --- daemon control with menu-title updates (shared by manual clicks and the watcher) ---

func startDaemonAndUpdateUI() {
	if err := startDaemon(); err != nil {
		fmt.Fprintln(os.Stderr, "start daemon:", err)
		return
	}
	mStartStop.SetTitle("■  Stop Daemon")
}

func stopDaemonAndUpdateUI() {
	daemonState.mu.Lock()
	stopDaemonLocked()
	daemonState.mu.Unlock()
	mStartStop.SetTitle("▶  Start Daemon")
}
# updated
# toggle
# path fix
