package uiserver

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"mobius/pkg/workbench"
)

func TestWorkbenchServerEndpoints(t *testing.T) {
	dir := t.TempDir()
	svc := workbench.NewService(nil, nil, nil, workbench.Options{
		WorkDir: dir,
		DataDir: filepath.Join(dir, ".mobius"),
		Version: "test",
	})
	defer svc.Close()

	srv := New(svc, "")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/snapshot")
	if err != nil {
		t.Fatalf("GET /api/snapshot: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var snap workbench.Snapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if snap.WorkDir != dir {
		t.Fatalf("expected workdir %q, got %q", dir, snap.WorkDir)
	}

	body, _ := json.Marshal(workbench.SendMessageRequest{ChatID: "preview", Input: "hello mobius"})
	resp2, err := http.Post(ts.URL+"/api/messages", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST /api/messages: %v", err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", resp2.StatusCode)
	}

	resp3, err := http.Get(ts.URL + "/api/artifacts/content?ref=../secret.txt")
	if err != nil {
		t.Fatalf("GET artifact: %v", err)
	}
	defer resp3.Body.Close()
	if resp3.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for traversal ref, got %d", resp3.StatusCode)
	}
}

func TestWorkbenchServerEmbeddedStaticFallback(t *testing.T) {
	dir := t.TempDir()
	svc := workbench.NewService(nil, nil, nil, workbench.Options{
		WorkDir: dir,
		DataDir: filepath.Join(dir, ".mobius"),
		Version: "test",
	})
	defer svc.Close()

	memFS := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<!doctype html><html><body>Mobius UI</body></html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log('mobius');")},
	}
	srv := NewWithFS(svc, "", memFS)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	for _, tc := range []struct {
		path string
		want string
	}{
		{path: "/", want: "Mobius UI"},
		{path: "/assets/app.js", want: "console.log('mobius')"},
		{path: "/customizations", want: "Mobius UI"},
	} {
		resp, err := http.Get(ts.URL + tc.path)
		if err != nil {
			t.Fatalf("GET %s: %v", tc.path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), tc.want) {
			t.Fatalf("GET %s: status=%d body=%q, want %q", tc.path, resp.StatusCode, string(body), tc.want)
		}
	}
}
