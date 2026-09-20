package api

import (
	"strings"
	"sync"
	"time"
)

const loginFailureWindow = 15 * time.Minute
const loginFailureLimit = 10

type loginFailureState struct {
	Count       int
	WindowStart time.Time
}

var loginFailures = struct {
	sync.Mutex
	items map[string]loginFailureState
}{items: map[string]loginFailureState{}}

func loginFailureKey(clientIP, username string) string {
	return strings.TrimSpace(clientIP) + "|" + strings.ToLower(strings.TrimSpace(username))
}

func loginBlocked(clientIP, username string, now time.Time) (bool, time.Duration) {
	loginFailures.Lock()
	defer loginFailures.Unlock()
	key := loginFailureKey(clientIP, username)
	state, ok := loginFailures.items[key]
	if !ok || now.Sub(state.WindowStart) >= loginFailureWindow {
		delete(loginFailures.items, key)
		return false, 0
	}
	if state.Count < loginFailureLimit {
		return false, 0
	}
	return true, loginFailureWindow - now.Sub(state.WindowStart)
}

func recordLoginFailure(clientIP, username string, now time.Time) {
	loginFailures.Lock()
	defer loginFailures.Unlock()
	key := loginFailureKey(clientIP, username)
	state := loginFailures.items[key]
	if state.WindowStart.IsZero() || now.Sub(state.WindowStart) >= loginFailureWindow {
		state = loginFailureState{WindowStart: now}
	}
	state.Count++
	loginFailures.items[key] = state
}

func clearLoginFailures(clientIP, username string) {
	loginFailures.Lock()
	delete(loginFailures.items, loginFailureKey(clientIP, username))
	loginFailures.Unlock()
}
