package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"runtime"
	"testing"
	"unsafe"
)

// Opt-in compatibility check: an in-memory SDK device with a fabricated
// identity, no real credential, no persistent SDK storage, and no destination.
func TestSDKProfileTransitionsWithoutAccount(t *testing.T) {
	path := os.Getenv("URNET_COMPAT_SDK")
	if path == "" {
		t.Skip("isolated SDK compatibility check not requested")
	}
	s, err := loadSDK(path)
	if err != nil {
		t.Fatal("SDK load failed")
	}
	defer s.close()
	if err := s.init(""); err != nil {
		t.Fatal("SDK in-memory initialization failed")
	}
	claims := []byte(`{"client_id":"11111111-2222-4333-8444-555555555555","network_id":"aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"}`)
	fakeJWT := "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0." + base64.RawURLEncoding.EncodeToString(claims) + ".AA"
	args := [][]byte{cString(fakeJWT), cString("offline compatibility test"), cString("windows amd64"), cString(appVersion), cString(s.newID())}
	settings := clientOnlySDKSettings(s.memory)
	var reason uintptr
	s.device = s.call("new_device_local", s.space, uintptr(unsafe.Pointer(&args[0][0])), uintptr(unsafe.Pointer(&args[1][0])), uintptr(unsafe.Pointer(&args[2][0])), uintptr(unsafe.Pointer(&args[3][0])), uintptr(unsafe.Pointer(&args[4][0])), uintptr(unsafe.Pointer(&settings[0])), uintptr(unsafe.Pointer(&reason)))
	runtime.KeepAlive(args)
	runtime.KeepAlive(settings)
	if reason != 0 {
		s.call("free_string", reason)
	}
	if s.device == 0 {
		t.Fatal("SDK did not create the synthetic in-memory device")
	}
	if err := s.useAutoProfile(); err != nil {
		t.Fatal("new SDK default auto profile was rejected")
	}
	if err := s.useSpeedProfile(); err != nil {
		t.Fatal("speed profile was rejected")
	}
	if err := s.useAutoProfile(); err != nil {
		t.Fatal("fallback to the new SDK auto profile was rejected")
	}
	ptr := s.call("device_get_performance_profile", s.device)
	if ptr == 0 {
		t.Fatal("new SDK did not return its explicit default profile")
	}
	var profile sdkPerformanceProfile
	err = json.Unmarshal([]byte(copyCString(ptr)), &profile)
	s.call("free_string", ptr)
	if err != nil || profile.WindowType != "auto" || profile.AllowDirect || !profile.PostQuantum {
		t.Fatal("unexpected automatic profile or encryption default")
	}
}
