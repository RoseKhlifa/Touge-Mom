//go:build !production

package main

import (
	"os"
	"strconv"
)

// packaged is false in a development build, which does not look for updates
// unless TOUGEMOM_UPDATE_URL names a test feed.
const packaged = false

// browserArgs lets a development build open the window's page to Chrome
// DevTools Protocol clients: set TOUGEMOM_DEVTOOLS_PORT, for example to 9222.
// Packages are built with -tags production and never accept this.
func browserArgs() []string {
	port, err := strconv.Atoi(os.Getenv("TOUGEMOM_DEVTOOLS_PORT"))
	if err != nil || port <= 0 || port > 65535 {
		return nil
	}
	return []string{"--remote-debugging-port=" + strconv.Itoa(port)}
}

// devJobs is how many jobs a development build pretends are running, from
// TOUGEMOM_DEV_JOBS: closing the window, the tray, the notifications and
// keeping the computer awake can be tried without doing homework.
func devJobs() int {
	n, err := strconv.Atoi(os.Getenv("TOUGEMOM_DEV_JOBS"))
	if err != nil || n < 0 {
		return 0
	}
	return n
}
