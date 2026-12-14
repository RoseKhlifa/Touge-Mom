package main

import "testing"

// Windows takes the request as this program makes it, which a mistake in
// REASON_CONTEXT's layout would make it refuse.
func TestStayAwakeAsksWindows(t *testing.T) {
	release, err := stayAwake("头歌妈妈的测试")
	if err != nil {
		t.Fatal(err)
	}
	release()
}
