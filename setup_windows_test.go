package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"nimaime/spdhelper/internal/tray"
)

func TestFirstRunSetup(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "config.json")
	opened := make(chan string, 1)
	finished := make(chan setupResult, 1)
	failed := make(chan error, 1)
	go func() {
		c, listener, err := runSetup(ctx, path, os.ErrNotExist, func(address string) error {
			opened <- address
			return nil
		})
		if err != nil {
			failed <- err
			return
		}
		finished <- setupResult{config: c, listener: listener}
	}()

	var page string
	select {
	case page = <-opened:
	case err := <-failed:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if response := setupRequest(t, ctx, http.MethodGet, page, "", ""); response.StatusCode != http.StatusOK {
		response.Body.Close()
		t.Fatalf("setup page returned %s", response.Status)
	} else {
		response.Body.Close()
	}
	pageURL, err := url.Parse(page)
	if err != nil {
		t.Fatal(err)
	}
	origin := pageURL.Scheme + "://" + pageURL.Host
	configURL := pageURL.ResolveReference(&url.URL{Path: "config"}).String()
	wantStatus := func(address, from, content string, want int) {
		t.Helper()
		response := setupRequest(t, ctx, http.MethodPost, address, from, content)
		response.Body.Close()
		if response.StatusCode != want {
			t.Fatalf("POST returned %d, want %d", response.StatusCode, want)
		}
	}
	wantStatus(origin+"/config", origin, "{}", http.StatusNotFound)
	wantStatus(configURL, "https://example.com", "{}", http.StatusForbidden)
	wantStatus(configURL, origin, "{}", http.StatusBadRequest)
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid submission created the configuration: %v", err)
	}

	content := strings.NewReplacer(
		`"base_url": ""`, `"base_url": "http://127.0.0.1"`,
		`"host": ""`, `"host": "127.0.0.1"`,
		`"listen": ":8080"`, `"listen": "127.0.0.1:0"`,
	).Replace(setupDraft(nil))
	var values map[string]json.RawMessage
	if err := json.Unmarshal([]byte(content), &values); err != nil {
		t.Fatal(err)
	}
	var database map[string]any
	if err := json.Unmarshal(values["database"], &database); err != nil {
		t.Fatal(err)
	}
	database["username"] = "readonly"
	values["database"], err = json.Marshal(database)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	response := setupRequest(t, ctx, http.MethodPost, configURL, origin, string(payload))
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("saving returned %s", response.Status)
	}
	var redirect struct{ URL string }
	if err := json.NewDecoder(response.Body).Decode(&redirect); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-finished:
		defer result.listener.Close()
		if redirect.URL != browserURL(result.listener.Addr()) || result.config.Database.Username != "readonly" {
			t.Fatalf("saved config and redirect do not match the active listener: %q", redirect.URL)
		}
	case err := <-failed:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	persisted, err := os.ReadFile(path)
	if err != nil || string(persisted) != string(payload) {
		t.Fatalf("configuration was not persisted: %v", err)
	}
}

func setupRequest(t *testing.T, ctx context.Context, method, address, origin, content string) *http.Response {
	t.Helper()
	request, err := http.NewRequestWithContext(ctx, method, address, strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	if origin != "" {
		request.Header.Set("Origin", origin)
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func TestBrowserURLUsesReachableHost(t *testing.T) {
	for bind, want := range map[string]string{
		"0.0.0.0:8080": "http://localhost:8080/",
		"[::]:8080":    "http://localhost:8080/",
		"[::1]:8080":   "http://[::1]:8080/",
		"127.0.0.1:81": "http://127.0.0.1:81/",
	} {
		address, err := net.ResolveTCPAddr("tcp", bind)
		if err != nil {
			t.Fatal(err)
		}
		if got := browserURL(address); got != want {
			t.Errorf("%s: got %q, want %q", bind, got, want)
		}
	}
}

func TestTrayRegistersAndHandlesSelection(t *testing.T) {
	if !interactiveDesktop() {
		t.Skip("requires the Windows desktop")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ready, selected := make(chan struct{}), make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		done <- tray.Run(ctx, "SPD Helper (test)", func() { close(ready) }, func() {
			select {
			case selected <- struct{}{}:
			default:
			}
		}, cancel)
	}()
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("tray setup failed: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	class := windows.StringToUTF16Ptr("SPDHelperTray")
	window, _, err := user32.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(class)), 0)
	if window == 0 {
		t.Fatalf("tray window missing: %v", err)
	}
	var owner uint32
	user32.NewProc("GetWindowThreadProcessId").Call(window, uintptr(unsafe.Pointer(&owner)))
	if owner != windows.GetCurrentProcessId() {
		t.Skip("another SPD Helper tray window is already running")
	}
	// Explorer delivers a left-button release as the low word of the tray callback.
	user32.NewProc("PostMessageW").Call(window, 0x8001, 0, 0x0202)
	select {
	case <-selected:
	case <-ctx.Done():
		t.Fatal("left-click callback was not delivered")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
