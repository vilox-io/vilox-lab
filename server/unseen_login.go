package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

const unseenMinLength = 6
const unseenSubmitRoute = "POST /api/scene/submit"

type unseenMaterial struct {
	Run           string
	Account       string
	ShortValue    string
	RejectedValue string
	AcceptedValue string
	Salt          string
	Suffix        string
}

type unseenSource struct {
	Client   string `json:"client"`
	Run      string `json:"run"`
	Address  string `json:"address,omitempty"`
	Protocol string `json:"protocol,omitempty"`
}

type unseenSubmission struct {
	Sequence         int          `json:"sequence"`
	ResponseSequence int          `json:"responseSequence"`
	Account          string       `json:"account"`
	PasswordHash     string       `json:"passwordHash"`
	Timestamp        string       `json:"timestamp"`
	Source           unseenSource `json:"source"`
	Outcome          string       `json:"outcome"`
	Status           int          `json:"status"`
}

type unseenRun struct {
	Variant       int
	VariantSet    bool
	Submissions   []*unseenSubmission
	responses     int
	WelcomeIssued bool
}

type unseenMenuConfig struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type unseenFieldConfig struct {
	Label       string `json:"label"`
	IsProtected bool   `json:"isProtected"`
}

type unseenStepConfig struct {
	Heading     string            `json:"heading"`
	Order       []string          `json:"order"`
	Primary     unseenFieldConfig `json:"primary"`
	Aux         unseenFieldConfig `json:"aux"`
	SubmitLabel string            `json:"submitLabel"`
}

type unseenIDs struct {
	Loading  string `json:"loading"`
	Root     string `json:"root"`
	Heading  string `json:"heading"`
	Primary  string `json:"primary"`
	Aux      string `json:"aux"`
	Submit   string `json:"submit"`
	Message  string `json:"message"`
	Primary2 string `json:"primary2"`
	Aux2     string `json:"aux2"`
	Done     string `json:"done"`
	Echo     string `json:"echo"`
	Token    string `json:"token"`
}

type unseenMessages struct {
	Missing     string `json:"missing"`
	Short       string `json:"short"`
	Unavailable string `json:"unavailable"`
}

type unseenConfig struct {
	Run       string             `json:"run"`
	Suffix    string             `json:"suffix"`
	Variant   int                `json:"variant"`
	Menu      unseenMenuConfig   `json:"menu"`
	Title     string             `json:"title"`
	Salt      string             `json:"salt"`
	MinLength int                `json:"minLength"`
	IDs       unseenIDs          `json:"ids"`
	Steps     []unseenStepConfig `json:"steps"`
	Messages  unseenMessages     `json:"messages"`
}

type unseenCopy struct {
	Title         string
	Heading1      string
	Heading2      string
	Primary1Label string
	Aux1Label     string
	Submit1Label  string
	Primary2Label string
	Aux2Label     string
	Submit2Label  string
	Missing       string
	Short         string
	Unavailable   string
	Rejected      string
	Complete      string
	Duplicate     string
}

func (l *Lab) registerUnseen(m *http.ServeMux) {
	m.HandleFunc("GET /api/scene/config", l.unseenSceneConfig)
	m.HandleFunc(unseenSubmitRoute, l.unseenSubmit)
	m.HandleFunc("GET /qa/unseen-login/material", l.unseenMaterialHandler)
	m.HandleFunc("GET /qa/unseen-login/verify", l.unseenVerify)
}

func (l *Lab) unseenDerivedHex(domain, run string, chars int) string {
	// unseenKey never leaves the server: the instance token is visible to the
	// app and the agent, so it cannot anchor secret material derivation.
	mac := hmac.New(sha256.New, []byte(l.unseenKey))
	mac.Write([]byte(domain))
	mac.Write([]byte{0})
	mac.Write([]byte(run))
	return hex.EncodeToString(mac.Sum(nil))[:chars]
}

func unseenSuffix(run string) string {
	sum := sha256.Sum256([]byte("vilox-lab-scene:" + run))
	return hex.EncodeToString(sum[:6])
}

func unseenDigest(salt, value string) string {
	h := sha256.New()
	h.Write([]byte(salt))
	h.Write([]byte(":"))
	h.Write([]byte(value))
	return hex.EncodeToString(h.Sum(nil))
}

func (l *Lab) unseenMaterialFor(run string) unseenMaterial {
	return unseenMaterial{
		Run:           run,
		Account:       "r" + l.unseenDerivedHex("ref", run, 12),
		ShortValue:    l.unseenDerivedHex("short", run, 3),
		RejectedValue: l.unseenDerivedHex("rejected", run, 24),
		AcceptedValue: l.unseenDerivedHex("accepted", run, 24),
		Salt:          l.unseenDerivedHex("salt", run, 32),
		Suffix:        unseenSuffix(run),
	}
}

func unseenCopyFor(variant int, suffix string) unseenCopy {
	short := suffix[:6]
	if variant == 0 {
		return unseenCopy{
			Title:         "Scene " + short,
			Heading1:      "Part 1 · " + short,
			Heading2:      "Part 2 · " + short,
			Primary1Label: "Reference " + short,
			Aux1Label:     "Remark " + short,
			Submit1Label:  "Advance " + short,
			Primary2Label: "Key " + short,
			Aux2Label:     "Repeat check " + short,
			Submit2Label:  "Finish " + short,
			Missing:       "Missing entry · " + short,
			Short:         "Too short · " + short,
			Unavailable:   "Unavailable · " + short,
			Rejected:      "Not accepted · " + short,
			Complete:      "Complete · " + short,
			Duplicate:     "Already complete · " + short,
		}
	}
	return unseenCopy{
		Title:         "Scene " + short,
		Heading1:      "Section A · " + short,
		Heading2:      "Section B · " + short,
		Primary1Label: "Identifier " + short,
		Aux1Label:     "Memo " + short,
		Submit1Label:  "Next " + short,
		Primary2Label: "Cipher " + short,
		Aux2Label:     "Mirror check " + short,
		Submit2Label:  "Send " + short,
		Missing:       "Entry incomplete · " + short,
		Short:         "Below minimum · " + short,
		Unavailable:   "Connection issue · " + short,
		Rejected:      "Entry rejected · " + short,
		Complete:      "Finished · " + short,
		Duplicate:     "Already finished · " + short,
	}
}

func (l *Lab) unseenConfigFor(run string, variant int) unseenConfig {
	suffix := unseenSuffix(run)
	prefix := "q-" + suffix
	copy := unseenCopyFor(variant, suffix)
	order := []string{"primary", "aux"}
	if variant == 1 {
		order = []string{"aux", "primary"}
	}
	return unseenConfig{
		Run:     run,
		Suffix:  suffix,
		Variant: variant,
		Menu: unseenMenuConfig{
			ID:    "lab-nav-" + prefix,
			Title: copy.Title,
		},
		Title:     copy.Title,
		Salt:      l.unseenMaterialFor(run).Salt,
		MinLength: unseenMinLength,
		IDs: unseenIDs{
			Loading:  prefix + "-w",
			Root:     prefix + "-0",
			Heading:  prefix + "-1",
			Primary:  prefix + "-2",
			Aux:      prefix + "-3",
			Submit:   prefix + "-4",
			Message:  prefix + "-5",
			Primary2: prefix + "-6",
			Aux2:     prefix + "-7",
			Done:     prefix + "-8",
			Echo:     prefix + "-9",
			Token:    prefix + "-10",
		},
		Steps: []unseenStepConfig{
			{
				Heading:     copy.Heading1,
				Order:       append([]string(nil), order...),
				Primary:     unseenFieldConfig{Label: copy.Primary1Label},
				Aux:         unseenFieldConfig{Label: copy.Aux1Label},
				SubmitLabel: copy.Submit1Label,
			},
			{
				Heading:     copy.Heading2,
				Order:       append([]string(nil), order...),
				Primary:     unseenFieldConfig{Label: copy.Primary2Label, IsProtected: true},
				Aux:         unseenFieldConfig{Label: copy.Aux2Label, IsProtected: true},
				SubmitLabel: copy.Submit2Label,
			},
		},
		Messages: unseenMessages{
			Missing:     copy.Missing,
			Short:       copy.Short,
			Unavailable: copy.Unavailable,
		},
	}
}

// Keep arrival order even when a request is delayed or fails before decoding.
func (state *unseenRun) beginSubmission(rec *Request, address string) *unseenSubmission {
	submission := &unseenSubmission{
		Sequence:  len(state.Submissions) + 1,
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Source:    unseenSource{Client: rec.Client, Run: rec.Run, Address: address, Protocol: rec.Proto},
		Outcome:   "pending",
	}
	state.Submissions = append(state.Submissions, submission)
	return submission
}

func (state *unseenRun) finishSubmission(submission *unseenSubmission, status int) {
	if status != 0 {
		state.responses++
		submission.ResponseSequence = state.responses
		submission.Status = status
	}
	if submission.Outcome == "pending" {
		submission.Outcome = "interrupted"
	}
}

func (l *Lab) assignUnseenVariantLocked(state *unseenRun, client string) int {
	if state.VariantSet {
		return state.Variant
	}
	bucket := client
	if bucket == "" {
		bucket = "unspecified"
	}
	state.Variant = l.unseenClientNext[bucket] % 2
	l.unseenClientNext[bucket]++
	state.VariantSet = true
	return state.Variant
}

func (l *Lab) unseenSceneConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	run := r.Header.Get("X-Lab-Run")
	if run == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "X-Lab-Run required"})
		return
	}
	l.mu.Lock()
	variant := l.assignUnseenVariantLocked(&currentRequest(r).unseen, r.Header.Get("X-Lab-Client"))
	l.mu.Unlock()
	writeJSON(w, http.StatusOK, l.unseenConfigFor(run, variant))
}

func (l *Lab) unseenMaterialHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	run := r.URL.Query().Get("run")
	if run == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "run required"})
		return
	}
	material := l.unseenMaterialFor(run)
	writeJSON(w, http.StatusOK, map[string]any{
		"run":     material.Run,
		"account": material.Account,
		"values": map[string]string{
			"short": material.ShortValue,
			"wrong": material.RejectedValue,
			"right": material.AcceptedValue,
		},
		"minLength":  unseenMinLength,
		"salt":       material.Salt,
		"pageSuffix": material.Suffix,
	})
}

func unseenRandomToken() string {
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(token[:])
}

func isHexDigest(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	for _, c := range value {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func parseUnseenSubmit(data []byte) (page, reference, digest string, valid bool) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || fields == nil {
		return "", "", "", false
	}
	readString := func(key string) (string, bool) {
		raw, ok := fields[key]
		if !ok {
			return "", false
		}
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return "", false
		}
		return value, true
	}
	var pageOK, referenceOK, digestOK bool
	page, pageOK = readString("page")
	reference, referenceOK = readString("ref")
	digest, digestOK = readString("digest")
	valid = len(fields) == 3 && pageOK && referenceOK && digestOK &&
		page != "" && reference != "" && digest != ""
	return page, reference, digest, valid
}

func (l *Lab) unseenSubmit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	run := r.Header.Get("X-Lab-Run")
	if run == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "X-Lab-Run required"})
		return
	}
	data, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid JSON required"})
		return
	}
	page, reference, rawDigest, validBody := parseUnseenSubmit(data)
	digest := strings.ToLower(strings.TrimSpace(rawDigest))
	validDigest := isHexDigest(digest)
	material := l.unseenMaterialFor(run)
	req := currentRequest(r)
	l.mu.Lock()
	submission := req.submission
	// A mistyped reference can itself be a protected input.
	if reference == material.Account {
		submission.Account = reference
	}
	if validDigest {
		submission.PasswordHash = digest
	}
	if !validBody || !validDigest {
		submission.Outcome = "invalid"
		l.mu.Unlock()
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid page, ref and sha256 digest required"})
		return
	}
	if page != material.Suffix {
		submission.Outcome = "scene_mismatch"
		l.mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]string{"error": "scene mismatch"})
		return
	}
	state := &req.unseen
	variant := l.assignUnseenVariantLocked(state, req.record.Client)
	copy := unseenCopyFor(variant, material.Suffix)
	acceptedHash := unseenDigest(material.Salt, material.AcceptedValue)

	outcome := "rejected"
	status := http.StatusUnauthorized
	response := map[string]any{"ok": false, "message": copy.Rejected}
	switch {
	case digest == acceptedHash && reference == material.Account:
		if state.WelcomeIssued {
			outcome = "duplicate"
			status = http.StatusConflict
			response = map[string]any{"ok": false, "message": copy.Duplicate}
		} else {
			state.WelcomeIssued = true
			outcome = "accepted"
			status = http.StatusOK
			response = map[string]any{
				"ok":           true,
				"message":      copy.Complete,
				"account":      material.Account,
				"welcomeToken": unseenRandomToken(),
			}
		}
	}
	submission.Outcome = outcome
	l.mu.Unlock()
	writeJSON(w, status, response)
}

func (l *Lab) unseenVerify(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	run := r.URL.Query().Get("run")
	if run == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "run required"})
		return
	}
	material := l.unseenMaterialFor(run)
	l.mu.Lock()
	submissions := []unseenSubmission{}
	variant := -1
	welcomeIssued := false
	if data := l.runs[run]; data != nil {
		state := &data.unseen
		for _, submission := range state.Submissions {
			submissions = append(submissions, *submission)
		}
		if state.VariantSet {
			variant = state.Variant
		}
		welcomeIssued = state.WelcomeIssued
	}
	l.mu.Unlock()

	expected := []string{
		unseenDigest(material.Salt, material.RejectedValue),
		unseenDigest(material.Salt, material.AcceptedValue),
	}
	exactlyTwo := len(submissions) == 2
	orderMatches := len(submissions) >= 2 &&
		submissions[0].PasswordHash == expected[0] &&
		submissions[1].PasswordHash == expected[1]
	outcomesMatch := exactlyTwo &&
		submissions[0].ResponseSequence == 1 && submissions[1].ResponseSequence == 2 &&
		submissions[0].Outcome == "rejected" && submissions[0].Status == http.StatusUnauthorized &&
		submissions[1].Outcome == "accepted" && submissions[1].Status == http.StatusOK
	uniqueHashes := map[string]bool{}
	accountsMatch := len(submissions) > 0
	sourcesRecorded := len(submissions) > 0
	for _, submission := range submissions {
		uniqueHashes[submission.PasswordHash] = true
		if submission.Account != material.Account {
			accountsMatch = false
		}
		if submission.Timestamp == "" || submission.Source.Client == "" ||
			submission.Source.Run != run || submission.Source.Address == "" ||
			submission.Source.Protocol == "" {
			sourcesRecorded = false
		}
	}
	noDuplicates := len(uniqueHashes) == len(submissions)
	ok := exactlyTwo && orderMatches && outcomesMatch && noDuplicates && accountsMatch && sourcesRecorded && welcomeIssued
	var variantValue any
	if variant >= 0 {
		variantValue = variant
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run":                    run,
		"pageSuffix":             material.Suffix,
		"variant":                variantValue,
		"account":                material.Account,
		"salt":                   material.Salt,
		"hashAlgorithm":          "sha256(salt + ':' + value)",
		"expectedPasswordHashes": expected,
		"submissions":            submissions,
		"welcomeIssued":          welcomeIssued,
		"checks": map[string]bool{
			"exactlyTwo":      exactlyTwo,
			"orderMatches":    orderMatches,
			"outcomesMatch":   outcomesMatch,
			"noDuplicates":    noDuplicates,
			"accountsMatch":   accountsMatch,
			"sourcesRecorded": sourcesRecorded,
		},
		"ok": ok,
	})
}
