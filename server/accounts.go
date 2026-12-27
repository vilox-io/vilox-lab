package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// Accounts belong to one test attempt. Concurrent devices never share a user,
// token or counter even when their fixture usernames are identical.
type Account struct {
	Username    string         `json:"username"`
	Password    string         `json:"-"`
	DisplayName string         `json:"displayName"`
	Tier        string         `json:"tier"`
	Counts      map[string]int `json:"counts"`
}

func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

func (l *Lab) registerAccounts(m *http.ServeMux) {
	m.HandleFunc("POST /qa/accounts", l.createAccount)
	m.HandleFunc("GET /qa/accounts/{username}", l.inspectAccount)
	m.HandleFunc("DELETE /qa/accounts/{username}", l.deleteAccount)
	m.HandleFunc("GET /api/account", l.accountHome)
	m.HandleFunc("GET /api/profile", l.accountProfile)
	m.HandleFunc("GET /api/search", l.accountSearch)
	m.HandleFunc("POST /api/logout", l.logout)
}

func (l *Lab) createAccount(w http.ResponseWriter, r *http.Request) {
	var body struct{ Run, Username, Password, DisplayName, Tier string }
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Run == "" ||
		body.Username == "" || len(body.Password) < 6 || body.DisplayName == "" ||
		(body.Tier != "basic" && body.Tier != "premium") {
		writeJSON(w, 400, map[string]string{"error": "run, username, password, displayName and basic/premium tier required"})
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	run := l.runLocked(body.Run)
	if run.accounts[body.Username] != nil {
		writeJSON(w, 409, map[string]string{"error": "account exists"})
		return
	}
	account := &Account{Username: body.Username, Password: body.Password,
		DisplayName: body.DisplayName, Tier: body.Tier,
		Counts: map[string]int{"login": 0, "home": 0, "profile": 0, "search": 0}}
	run.accounts[body.Username] = account
	writeJSON(w, 201, account)
}

func (l *Lab) inspectAccount(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var account *Account
	if run := l.runs[r.URL.Query().Get("run")]; run != nil {
		account = run.accounts[r.PathValue("username")]
	}
	if account == nil {
		writeJSON(w, 200, map[string]bool{"exists": false})
		return
	}
	writeJSON(w, 200, map[string]any{"exists": true, "account": account})
}

func (l *Lab) deleteAccount(w http.ResponseWriter, r *http.Request) {
	id, username := r.URL.Query().Get("run"), r.PathValue("username")
	if id == "" {
		writeJSON(w, 400, map[string]string{"error": "run required"})
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if run := l.runs[id]; run != nil {
		delete(run.accounts, username)
		for token, owner := range run.sessions {
			if owner == username {
				delete(run.sessions, token)
			}
		}
	}
	writeJSON(w, 200, map[string]bool{"deleted": true})
}

// Caller holds mu through the response so deletion cannot race a response that
// claims an account still exists. Tokens are checked against both user and run.
func (l *Lab) authenticated(w http.ResponseWriter, r *http.Request) *Account {
	run := currentRequest(r)
	username, ok := run.sessions[bearer(r)]
	if !ok {
		writeJSON(w, 401, map[string]string{"error": "authentication required"})
		return nil
	}
	account := run.accounts[username]
	if account == nil {
		writeJSON(w, 401, map[string]string{"error": "account removed"})
	}
	return account
}

func (l *Lab) accountHome(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if account := l.authenticated(w, r); account != nil {
		account.Counts["home"]++
		writeJSON(w, 200, map[string]string{"username": account.Username,
			"displayName": account.DisplayName, "tier": account.Tier})
	}
}

func (l *Lab) accountProfile(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if account := l.authenticated(w, r); account != nil {
		account.Counts["profile"]++
		writeJSON(w, 200, map[string]string{"displayName": account.DisplayName,
			"tier": account.Tier, "badge": account.Tier + " member"})
	}
}

func (l *Lab) accountSearch(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if account := l.authenticated(w, r); account != nil {
		account.Counts["search"]++
		query := r.URL.Query().Get("q")
		items := []string{}
		if query != "" {
			items = append(items, query+" · 1", query+" · 2")
		}
		writeJSON(w, 200, map[string]any{"query": query, "items": items})
	}
}

func (l *Lab) logout(w http.ResponseWriter, r *http.Request) {
	if _, err := io.Copy(io.Discard, http.MaxBytesReader(w, r.Body, 4096)); err != nil {
		writeJSON(w, 400, map[string]string{"error": "invalid logout body"})
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.authenticated(w, r) == nil {
		return
	}
	delete(currentRequest(r).sessions, bearer(r))
	writeJSON(w, 200, map[string]bool{"loggedOut": true})
}
