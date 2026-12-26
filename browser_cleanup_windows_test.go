//go:build windows

package chromedp

import (
	"os"
	"testing"
	"time"
)

func TestNativeBrowserCleanup(t *testing.T) {
	exe := os.Getenv("CHROMEDP_TEST_EXE")
	profile := os.Getenv("CHROMEDP_TEST_PROFILE")

	if exe == "" || profile == "" {
		t.Skip("explicit test paths required")
	}

	start := time.Now()

	if err := KillBrowserProcesses(exe, profile); err != nil {
		t.Fatal(err)
	}

	t.Logf("Cleanup duration: %s", time.Since(start))

	info, err := os.Stat(profile)

	if err != nil || !info.IsDir() {
		t.Fatal("Persistent profile missing")
	}

	t.Log("Persistent profile preserved")
}
