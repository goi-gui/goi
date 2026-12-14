//go:build android

package platform

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// The Android secure store is a fourth queue between Go and the activity: the
// value is encrypted with an AndroidKeyStore key and kept in the app's private
// preferences. The poll asks for one request line at a time and answers with
// CompleteSecureRequest; the call blocks, like the file picker, because the
// answer belongs to the operation the caller asked for.

type secureResult struct {
	value string
	err   string
}

// secureRequest is the JSON line the activity parses.
type secureRequest struct {
	ID      int    `json:"id"`
	Op      string `json:"op"`
	Service string `json:"service,omitempty"`
	Key     string `json:"key,omitempty"`
	Value   string `json:"value,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

var (
	secureMu    sync.Mutex
	secureSeq   int
	secureQueue []string
	secureWait  = map[int]chan secureResult{}
)

var errSecureCanceled = errors.New("goi: secure prompt canceled")

func secureCall(req secureRequest) (string, error) {
	secureMu.Lock()
	secureSeq++
	req.ID = secureSeq
	line, err := json.Marshal(req)
	if err != nil {
		secureMu.Unlock()
		return "", err
	}
	ch := make(chan secureResult, 1)
	secureWait[req.ID] = ch
	secureQueue = append(secureQueue, string(line))
	secureMu.Unlock()

	select {
	case res := <-ch:
		if res.err != "" {
			return "", secureError(res.err)
		}
		return res.value, nil
	case <-time.After(2 * time.Minute):
		secureMu.Lock()
		delete(secureWait, req.ID)
		secureMu.Unlock()
		return "", errors.New("goi: secure request timed out")
	}
}

// secureError maps the activity's short error names to the package errors.
func secureError(reason string) error {
	switch reason {
	case "not found":
		return ErrSecureNotFound
	case "canceled":
		return errSecureCanceled
	case "biometric unavailable":
		return ErrBiometricUnsupported
	}
	return fmt.Errorf("goi: secure storage: %s", reason)
}

// SecureSet stores value under service/key.
func SecureSet(service, key, value string) error {
	_, err := secureCall(secureRequest{Op: "set", Service: service, Key: key, Value: value})
	return err
}

// SecureGet reads the value keyed by service/key.
func SecureGet(service, key string) (string, error) {
	return secureCall(secureRequest{Op: "get", Service: service, Key: key})
}

// SecureDelete removes the value keyed by service/key.
func SecureDelete(service, key string) error {
	_, err := secureCall(secureRequest{Op: "delete", Service: service, Key: key})
	return err
}

// BiometricsAvailable reports that Android has a biometric prompt. The device
// may still have nothing enrolled; Authenticate then reports
// ErrBiometricUnsupported.
func BiometricsAvailable() bool { return true }

// Authenticate shows the system biometric prompt. A canceled prompt is not an
// error: it returns false, nil.
func Authenticate(reason string) (bool, error) {
	value, err := secureCall(secureRequest{Op: "auth", Reason: reason})
	if errors.Is(err, errSecureCanceled) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return value == "ok", nil
}

// TakeSecureRequest returns the next request line for the activity, or "" when
// the queue is empty. The generated Android entry hands it to Java.
func TakeSecureRequest() string {
	secureMu.Lock()
	defer secureMu.Unlock()
	if len(secureQueue) == 0 {
		return ""
	}
	line := secureQueue[0]
	secureQueue = secureQueue[1:]
	return line
}

// CompleteSecureRequest delivers the activity's answer to the waiting call.
// value is the secret or "ok"; reason is "not found", "canceled", "biometric
// unavailable" or a short diagnostic without any secret.
func CompleteSecureRequest(id int, value, reason string) {
	secureMu.Lock()
	ch := secureWait[id]
	delete(secureWait, id)
	secureMu.Unlock()
	if ch != nil {
		ch <- secureResult{value: value, err: reason}
	}
}
