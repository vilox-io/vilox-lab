package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func getWeb(t *testing.T, server *httptest.Server, path string) (int, http.Header, []byte) {
	t.Helper()
	response, err := server.Client().Get(server.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, response.Header, body
}

func TestHybridDocumentUsesBackendOriginByDefault(t *testing.T) {
	lab := NewLab()
	lab.webOrigin = "http://lab.vilox.test:8787"
	server := httptest.NewServer(lab)
	defer server.Close()

	status, header, body := getWeb(t, server, "/web/hybrid?from=native")
	if status != http.StatusOK {
		t.Fatalf("hybrid status = %d", status)
	}
	if got := header.Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("hybrid content type = %q", got)
	}
	if got := header.Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("hybrid cache control = %q", got)
	}
	text := string(body)
	if !strings.Contains(text, "const server = serverOverride || location.origin") {
		t.Fatal("hybrid document does not default the frame to its own backend origin")
	}
	if !strings.Contains(text, "if (serverOverride)") ||
		!strings.Contains(text, "event.source !== frame.contentWindow") ||
		!strings.Contains(text, "event.origin !== location.origin") {
		t.Fatal("hybrid document does not expose a conditional browser-origin proof")
	}
	if !strings.Contains(text, "frame.src = server.replace(/\\/$/, '') + '/web/frame'") {
		t.Fatal("hybrid document changed the frame URL path or query")
	}
	frameStatus, _, frameBody := getWeb(t, server, "/web/frame")
	if !strings.Contains(string(frameBody), `const parentOrigin="http://lab.vilox.test:8787"`) ||
		frameStatus != http.StatusOK || !strings.Contains(string(frameBody), "parent.postMessage({type:'lab-frame-ready'},parentOrigin)") {
		t.Fatal("frame document does not target the fixture's known web origin")
	}
	preparationStatus, _, preparationBody := getWeb(t, server, "/qa/preparation")
	var preparation map[string]string
	if preparationStatus != http.StatusOK || json.Unmarshal(preparationBody, &preparation) != nil ||
		preparation["webOrigin"] != "http://lab.vilox.test:8787" {
		t.Fatal("preparation does not report the fixture web origin")
	}
	if !strings.Contains(text, `viloxlab://screen/hybrid?from=web`) {
		t.Fatal("hybrid document lost the web-to-native deep link")
	}
}

func TestHybridMediaAssetsAreServedFromEmbeddedFixture(t *testing.T) {
	server := httptest.NewServer(NewLab())
	defer server.Close()

	for path, contentType := range map[string]string{
		"/web/lab-poster.png": "image/png",
		"/web/lab-clip.mp4":   "video/mp4",
	} {
		status, header, body := getWeb(t, server, path)
		if status != http.StatusOK {
			t.Fatalf("%s status = %d", path, status)
		}
		if got := header.Get("Content-Type"); got != contentType {
			t.Fatalf("%s content type = %q", path, got)
		}
		embedded, err := webFiles.ReadFile("web/media/" + strings.TrimPrefix(path, "/web/"))
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != string(embedded) {
			t.Fatalf("%s body differs from embedded fixture", path)
		}
	}
}

func TestHybridVideoAcceptsRangeRequests(t *testing.T) {
	server := httptest.NewServer(NewLab())
	defer server.Close()

	request, err := http.NewRequest(http.MethodGet, server.URL+"/web/lab-clip.mp4", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Range", "bytes=0-3")
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusPartialContent {
		t.Fatalf("range status = %d", response.StatusCode)
	}
	if len(body) != 4 {
		t.Fatalf("range body length = %d", len(body))
	}
}
