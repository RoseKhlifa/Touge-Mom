package main

import "golang.org/x/sys/windows/registry"

// noticesOff reports whether Windows keeps the program's notifications from
// showing: the notifications of all programs turned off in its settings (the
// first value on Windows 10, the second on Windows 11), or this program's.
func noticesOff() bool {
	const settings = `Software\Microsoft\Windows\CurrentVersion\`
	for _, value := range []struct{ key, name string }{
		{settings + `PushNotifications`, "ToastEnabled"},
		{settings + `Notifications\Settings`, "NOC_GLOBAL_SETTING_TOASTS_ENABLED"},
		{settings + `Notifications\Settings\` + appName, "Enabled"},
	} {
		if registryZero(value.key, value.name) {
			return true
		}
	}
	return false
}

// registryZero reports whether the user's registry holds the number 0 under
// key and name; a missing value is not 0.
func registryZero(key, name string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	n, _, err := k.GetIntegerValue(name)
	return err == nil && n == 0
}
