package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// webFiles is the backend-owned hybrid fixture. Serving it over HTTP gives the
// document the Lab backend origin required by workspace data-scope checks.
//
//go:embed web
var webFiles embed.FS

var webAssets = map[string]struct {
	path        string
	contentType string
}{
	"/web/hybrid":         {"web/hybrid.html", "text/html; charset=utf-8"},
	"/web/hybrid.html":    {"web/hybrid.html", "text/html; charset=utf-8"},
	"/web/lab-poster.png": {"web/media/lab-poster.png", "image/png"},
	"/web/lab-clip.mp4":   {"web/media/lab-clip.mp4", "video/mp4"},
}

func (l *Lab) registerWeb(m *http.ServeMux) {
	for route, asset := range webAssets {
		m.HandleFunc("GET "+route, serveWebAsset(asset.path, asset.contentType))
	}
	m.HandleFunc("GET /web/frame", l.frame)
}

func serveWebAsset(path, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := webFiles.ReadFile(path)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such web asset"})
			return
		}
		w.Header().Set("Content-Type", contentType)
		// The fixture can change with the backend build; force validation instead
		// of letting a WebView reuse a document from an earlier server instance.
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, path, time.Time{}, bytes.NewReader(data))
	}
}

func (l *Lab) frame(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	parentOrigin, _ := json.Marshal(l.webOrigin)
	_, _ = io.WriteString(w, `<!doctype html><html><head><meta charset="utf-8"><title>Vilox Lab Frame</title></head><body>
<button id="lab-frame-button">Frame button</button>
<p id="lab-frame-result">Frame clicks: 0</p>
<script>
let n=0;
document.getElementById('lab-frame-button').onclick=()=>{n++;document.getElementById('lab-frame-result').textContent='Frame clicks: '+n;};
const parentOrigin=`+string(parentOrigin)+`;
if(parentOrigin)parent.postMessage({type:'lab-frame-ready'},parentOrigin);
</script>
</body></html>`)
}
