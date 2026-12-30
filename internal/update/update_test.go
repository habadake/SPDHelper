package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"nimaime/spdhelper/internal/version"
)

func TestRepositoryAndVersion(t *testing.T) {
	endpoint, err := RepositoryURL("https://github.com/example/project.git")
	if err != nil || endpoint != "https://api.github.com/repos/example/project/releases/latest" {
		t.Fatalf("endpoint=%q, err=%v", endpoint, err)
	}
	for _, input := range []string{"http://github.com/org/repo", "https://github.com.evil/org/repo", "https://github.com/org/repo/releases"} {
		if _, err := RepositoryURL(input); err == nil {
			t.Fatalf("accepted %s", input)
		}
	}
	current, _ := parseVersion(version.Current)
	for _, tag := range []string{version.Current, "V" + version.Current, "1.0.0-rc.1", "broken"} {
		if newer(tag) {
			t.Fatalf("unexpected update %s", tag)
		}
	}
	if !newer(fmt.Sprintf("v%d.%d.0", current[0], current[1]+1)) {
		t.Fatal("minor update not detected")
	}
	if !newer(fmt.Sprintf("v%d.%d.%d", current[0], current[1], current[2]+1)) {
		t.Fatal("patch update not detected")
	}
}

func TestWriteVerifiedAsset(t *testing.T) {
	data := []byte("release")
	a := asset{Size: int64(len(data)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(data))}
	for _, tc := range []struct {
		name  string
		body  []byte
		valid bool
	}{
		{"matches", data, true},
		{"wrong digest", []byte("changed"), false},
		{"too short", data[:len(data)-1], false},
		{"too long", append(bytes.Clone(data), 0), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := writeVerifiedAsset(bytes.NewReader(tc.body), a, filepath.Join(t.TempDir(), "upload")); (err == nil) != tc.valid {
				t.Fatalf("validation error = %v, want valid = %t", err, tc.valid)
			}
		})
	}
}

func TestReleaseCheckAndDownload(t *testing.T) {
	data := []byte("release executable fixture")
	selected := asset{ID: 1, Name: assetName(), Size: int64(len(data)), Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(data))}
	current, _ := parseVersion(version.Current)
	tag := fmt.Sprintf("v%d.%d.%d", current[0], current[1], current[2]+1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			_ = json.NewEncoder(w).Encode(release{Tag: tag, Assets: []asset{selected}})
		case "/releases/assets/1":
			if r.Header.Get("Accept") != "application/octet-stream" {
				t.Error("missing download accept header")
			}
			_, _ = w.Write(data)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	manager := &Manager{Endpoint: server.URL + "/releases/latest"}
	ctx := context.Background()
	status, a, err := manager.latest(ctx)
	if err != nil || !status.Available || a != selected {
		t.Fatalf("status=%+v, asset=%+v, error=%v", status, a, err)
	}
	target := filepath.Join(t.TempDir(), "candidate")
	if err := manager.download(ctx, a, target); err != nil {
		t.Fatal(err)
	}
	actual, err := os.ReadFile(target)
	if err != nil || string(actual) != string(data) {
		t.Fatalf("download=%q, error=%v", actual, err)
	}
	a.Digest = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("different")))
	if err := manager.download(ctx, a, target+"-invalid"); err == nil {
		t.Fatal("invalid digest accepted")
	}
}
