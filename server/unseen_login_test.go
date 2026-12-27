package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type unseenMaterialResponse struct {
	Run     string `json:"run"`
	Account string `json:"account"`
	Values  struct {
		Short string `json:"short"`
		Wrong string `json:"wrong"`
		Right string `json:"right"`
	} `json:"values"`
	MinLength  int    `json:"minLength"`
	Salt       string `json:"salt"`
	PageSuffix string `json:"pageSuffix"`
}

type unseenVerifyResponse struct {
	Run                    string             `json:"run"`
	PageSuffix             string             `json:"pageSuffix"`
	Variant                *int               `json:"variant"`
	Account                string             `json:"account"`
	Salt                   string             `json:"salt"`
	HashAlgorithm          string             `json:"hashAlgorithm"`
	ExpectedPasswordHashes []string           `json:"expectedPasswordHashes"`
	Submissions            []unseenSubmission `json:"submissions"`
	WelcomeIssued          bool               `json:"welcomeIssued"`
	Checks                 map[string]bool    `json:"checks"`
	OK                     bool               `json:"ok"`
}

func testHTTP(t *testing.T, server *httptest.Server, method, path string, body any, headers map[string]string) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequest(method, server.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, data
}

func appHeaders(lab *Lab, run, client string) map[string]string {
	return map[string]string{
		"X-Lab-Client":          client,
		"X-Lab-Run":             run,
		"X-Lab-Server-Instance": lab.instance,
	}
}

func getUnseenConfig(t *testing.T, server *httptest.Server, lab *Lab, run, client string) (unseenConfig, []byte) {
	t.Helper()
	code, body := testHTTP(t, server, http.MethodGet, "/api/scene/config", nil, appHeaders(lab, run, client))
	if code != http.StatusOK {
		t.Fatalf("config status = %d", code)
	}
	var config unseenConfig
	if err := json.Unmarshal(body, &config); err != nil {
		t.Fatal(err)
	}
	return config, body
}

func getUnseenMaterial(t *testing.T, server *httptest.Server, run string) unseenMaterialResponse {
	t.Helper()
	code, body := testHTTP(t, server, http.MethodGet, "/qa/unseen-login/material?run="+url.QueryEscape(run), nil, nil)
	if code != http.StatusOK {
		t.Fatalf("material status = %d", code)
	}
	var material unseenMaterialResponse
	if err := json.Unmarshal(body, &material); err != nil {
		t.Fatal(err)
	}
	return material
}

func getUnseenVerify(t *testing.T, server *httptest.Server, run string) (unseenVerifyResponse, []byte) {
	t.Helper()
	code, body := testHTTP(t, server, http.MethodGet, "/qa/unseen-login/verify?run="+url.QueryEscape(run), nil, nil)
	if code != http.StatusOK {
		t.Fatalf("verify status = %d", code)
	}
	var verification unseenVerifyResponse
	if err := json.Unmarshal(body, &verification); err != nil {
		t.Fatal(err)
	}
	return verification, body
}

func assertOpaque(t *testing.T, value string) {
	t.Helper()
	lower := strings.ToLower(value)
	for _, word := range []string{"login", "user", "pass"} {
		if strings.Contains(lower, word) {
			t.Fatalf("visible control text contains forbidden fragment %q", word)
		}
	}
}

func assertUnseenConfigOpaque(t *testing.T, config unseenConfig) {
	t.Helper()
	for _, value := range []string{
		config.Title, config.Menu.ID, config.Menu.Title,
		config.IDs.Loading, config.IDs.Root, config.IDs.Heading, config.IDs.Primary,
		config.IDs.Aux, config.IDs.Submit, config.IDs.Message, config.IDs.Primary2,
		config.IDs.Aux2, config.IDs.Done, config.IDs.Echo, config.IDs.Token,
	} {
		assertOpaque(t, value)
	}
	for _, step := range config.Steps {
		assertOpaque(t, step.Heading)
		assertOpaque(t, step.Primary.Label)
		assertOpaque(t, step.Aux.Label)
		assertOpaque(t, step.SubmitLabel)
	}
	assertOpaque(t, config.Messages.Missing)
	assertOpaque(t, config.Messages.Short)
	assertOpaque(t, config.Messages.Unavailable)
	if len(config.Suffix) != 12 {
		t.Fatalf("suffix length = %d", len(config.Suffix))
	}
	if len(config.Salt) != 32 {
		t.Fatalf("salt length = %d", len(config.Salt))
	}
	if config.MinLength != unseenMinLength {
		t.Fatalf("minLength = %d", config.MinLength)
	}
}

// The three hexadecimal characters of a short input may be part of the
// published salt or a digest. Inspect decoded JSON strings and retain the
// substring checks for both full inputs, including escaped JSON values.
func assertNoUnseenValues(t *testing.T, body []byte, material unseenMaterialResponse) {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(body))
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		value, ok := token.(string)
		if ok && (value == material.Values.Short ||
			strings.Contains(value, material.Values.Wrong) || strings.Contains(value, material.Values.Right)) {
			t.Fatal("response exposed an input value")
		}
	}
}

func TestUnseenSceneConfigIsRunScopedAndOpaque(t *testing.T) {
	lab := NewLab()
	lab.unseenKey = "offline-fixture"
	server := httptest.NewServer(lab)
	defer server.Close()

	// This sample includes the short input inside an independently verified salt.
	run := "sample-36"
	material := getUnseenMaterial(t, server, run)
	if !strings.Contains(material.Salt, material.Values.Short) {
		t.Fatal("fixture must exercise a short substring in the salt")
	}
	first, firstBody := getUnseenConfig(t, server, lab, run, "android")
	second, _ := getUnseenConfig(t, server, lab, run, "android")

	if first.Suffix != material.PageSuffix || first.Salt != material.Salt {
		t.Fatal("config material mismatch")
	}
	if first.Variant != second.Variant || first.Steps[0].SubmitLabel != second.Steps[0].SubmitLabel {
		t.Fatal("same run changed config")
	}
	if first.Menu.ID != "lab-nav-q-"+first.Suffix || first.Title != first.Menu.Title {
		t.Fatal("derived menu identity mismatch")
	}
	assertUnseenConfigOpaque(t, first)

	if len(first.Steps) != 2 {
		t.Fatalf("step count = %d", len(first.Steps))
	}
	if first.Steps[0].Primary.IsProtected || first.Steps[0].Aux.IsProtected {
		t.Fatal("first step must contain only public inputs")
	}
	if !first.Steps[1].Primary.IsProtected || !first.Steps[1].Aux.IsProtected {
		t.Fatal("second step must contain protected inputs")
	}
	if bytes.Contains(firstBody, []byte(material.Account)) {
		t.Fatal("config exposed the account")
	}
	assertNoUnseenValues(t, firstBody, material)
}

func TestUnseenVariantsAlternatePerClient(t *testing.T) {
	lab := NewLab()
	server := httptest.NewServer(lab)
	defer server.Close()

	androidA, _ := getUnseenConfig(t, server, lab, "android-run-a", "android")
	androidB, _ := getUnseenConfig(t, server, lab, "android-run-b", "android")
	androidRepeat, _ := getUnseenConfig(t, server, lab, "android-run-a", "android")
	if androidA.Variant == androidB.Variant {
		t.Fatal("consecutive android runs reused a variant")
	}
	if androidRepeat.Variant != androidA.Variant {
		t.Fatal("run variant was not stable")
	}
	if strings.Join(androidA.Steps[0].Order, ",") == strings.Join(androidB.Steps[0].Order, ",") {
		t.Fatal("consecutive runs did not change field order")
	}
	if strings.Join(androidA.Steps[1].Order, ",") == strings.Join(androidB.Steps[1].Order, ",") {
		t.Fatal("second step did not change field order")
	}
	if androidA.Steps[0].Primary.Label == androidB.Steps[0].Primary.Label ||
		androidA.Steps[0].Aux.Label == androidB.Steps[0].Aux.Label ||
		androidA.Steps[0].SubmitLabel == androidB.Steps[0].SubmitLabel ||
		androidA.Steps[1].Primary.Label == androidB.Steps[1].Primary.Label ||
		androidA.Steps[1].Aux.Label == androidB.Steps[1].Aux.Label ||
		androidA.Steps[1].SubmitLabel == androidB.Steps[1].SubmitLabel ||
		androidA.Messages.Missing == androidB.Messages.Missing ||
		androidA.Messages.Short == androidB.Messages.Short {
		t.Fatal("consecutive runs did not change copy")
	}

	iosA, _ := getUnseenConfig(t, server, lab, "ios-run-a", "ios")
	iosB, _ := getUnseenConfig(t, server, lab, "ios-run-b", "ios")
	if iosA.Variant == iosB.Variant {
		t.Fatal("consecutive ios runs reused a variant")
	}

	harmonyA, _ := getUnseenConfig(t, server, lab, "harmony-run-a", "harmony")
	harmonyB, _ := getUnseenConfig(t, server, lab, "harmony-run-b", "harmony")
	if harmonyA.Variant == harmonyB.Variant {
		t.Fatal("consecutive harmony runs reused a variant")
	}
}

func TestUnseenRejectsRawValuesAndRequiresDigest(t *testing.T) {
	lab := NewLab()
	server := httptest.NewServer(lab)
	defer server.Close()

	run := "raw-value-run"
	config, _ := getUnseenConfig(t, server, lab, run, "android")
	material := getUnseenMaterial(t, server, run)
	code, _ := testHTTP(t, server, http.MethodPost, "/api/scene/submit", map[string]any{
		"page":  config.Suffix,
		"ref":   material.Account,
		"value": material.Values.Wrong,
	}, appHeaders(lab, run, "android"))
	if code != http.StatusBadRequest {
		t.Fatalf("raw value status = %d", code)
	}
	verification, verifyBody := getUnseenVerify(t, server, run)
	if verification.OK || len(verification.Submissions) != 1 {
		t.Fatal("raw value was not recorded as an invalid submission")
	}
	if verification.Submissions[0].PasswordHash != "" ||
		verification.Submissions[0].Outcome != "invalid" ||
		verification.Submissions[0].Account != material.Account {
		t.Fatal("invalid submission did not preserve audit fields safely")
	}
	if bytes.Contains(verifyBody, []byte(material.Values.Wrong)) {
		t.Fatal("raw value leaked into verification response")
	}

	runWithDigest := "raw-plus-digest-run"
	config, _ = getUnseenConfig(t, server, lab, runWithDigest, "android")
	material = getUnseenMaterial(t, server, runWithDigest)
	code, _ = testHTTP(t, server, http.MethodPost, "/api/scene/submit", map[string]any{
		"page":   config.Suffix,
		"ref":    material.Account,
		"digest": unseenDigest(config.Salt, material.Values.Wrong),
		"value":  material.Values.Wrong,
	}, appHeaders(lab, runWithDigest, "android"))
	if code != http.StatusBadRequest {
		t.Fatalf("raw field alongside digest status = %d", code)
	}
	verification, verifyBody = getUnseenVerify(t, server, runWithDigest)
	if verification.OK || len(verification.Submissions) != 1 ||
		verification.Submissions[0].Outcome != "invalid" {
		t.Fatal("unknown raw field was not rejected as invalid submission")
	}
	if bytes.Contains(verifyBody, []byte(material.Values.Wrong)) {
		t.Fatal("raw value alongside digest leaked into verification response")
	}
	// A valid second submission cannot turn an invalid first request into
	// a rejected password attempt, even if the first digest was correct.
	code, _ = testHTTP(t, server, http.MethodPost, "/api/scene/submit", map[string]any{
		"page": config.Suffix, "ref": material.Account,
		"digest": unseenDigest(config.Salt, material.Values.Right),
	}, appHeaders(lab, runWithDigest, "android"))
	verification, _ = getUnseenVerify(t, server, runWithDigest)
	if code != http.StatusOK || verification.OK || !verification.Checks["orderMatches"] ||
		verification.Checks["outcomesMatch"] || len(verification.Submissions) != 2 ||
		verification.Submissions[1].Outcome != "accepted" {
		t.Fatal("invalid then accepted must not pass verification")
	}
}

func TestUnseenSubmissionOrderDigestsAndOneTimeToken(t *testing.T) {
	lab := NewLab()
	server := httptest.NewServer(lab)
	defer server.Close()

	run := "ordered-digest-run"
	config, _ := getUnseenConfig(t, server, lab, run, "android")
	material := getUnseenMaterial(t, server, run)
	headers := appHeaders(lab, run, "android")
	if len(material.Values.Short) >= config.MinLength {
		t.Fatal("short value does not violate local rule")
	}
	if len(material.Values.Wrong) < config.MinLength || len(material.Values.Right) < config.MinLength {
		t.Fatal("submitted values do not satisfy local rule")
	}
	if material.Values.Wrong == material.Values.Right {
		t.Fatal("wrong and right values must differ")
	}

	wrongDigest := unseenDigest(config.Salt, material.Values.Wrong)
	rightDigest := unseenDigest(config.Salt, material.Values.Right)
	code, wrongBody := testHTTP(t, server, http.MethodPost, "/api/scene/submit", map[string]any{
		"page": config.Suffix, "ref": material.Account, "digest": wrongDigest,
	}, headers)
	if code != http.StatusUnauthorized {
		t.Fatalf("wrong digest status = %d", code)
	}
	var wrongReply map[string]any
	if err := json.Unmarshal(wrongBody, &wrongReply); err != nil {
		t.Fatal(err)
	}
	message, _ := wrongReply["message"].(string)
	if message == "" {
		t.Fatal("missing deterministic rejection text")
	}
	assertOpaque(t, message)
	if message != unseenCopyFor(config.Variant, config.Suffix).Rejected {
		t.Fatal("unexpected text in rejection")
	}
	assertNoUnseenValues(t, wrongBody, material)

	code, rightBody := testHTTP(t, server, http.MethodPost, "/api/scene/submit", map[string]any{
		"page": config.Suffix, "ref": material.Account, "digest": rightDigest,
	}, headers)
	if code != http.StatusOK {
		t.Fatalf("right digest status = %d", code)
	}
	var rightReply map[string]any
	if err := json.Unmarshal(rightBody, &rightReply); err != nil {
		t.Fatal(err)
	}
	token, _ := rightReply["welcomeToken"].(string)
	completeMessage, _ := rightReply["message"].(string)
	if len(token) != 32 || rightReply["ok"] != true ||
		rightReply["account"] != material.Account || completeMessage == "" {
		t.Fatal("success reply missing one-time completion material")
	}
	assertOpaque(t, completeMessage)
	assertNoUnseenValues(t, rightBody, material)
	assertOpaque(t, token)

	verification, verifyBody := getUnseenVerify(t, server, run)
	if !verification.OK || !verification.WelcomeIssued {
		t.Fatal("ordered submissions were not accepted")
	}
	for _, key := range []string{"exactlyTwo", "orderMatches", "outcomesMatch", "noDuplicates", "accountsMatch", "sourcesRecorded"} {
		if !verification.Checks[key] {
			t.Fatalf("check %s failed", key)
		}
	}
	if len(verification.Submissions) != 2 ||
		verification.Submissions[0].PasswordHash != wrongDigest ||
		verification.Submissions[1].PasswordHash != rightDigest {
		t.Fatal("submission hashes or order mismatch")
	}
	if verification.Submissions[0].Source.Client != "android" ||
		verification.Submissions[0].Source.Run != run ||
		verification.Submissions[0].Source.Address == "" ||
		verification.Submissions[0].Source.Protocol == "" ||
		verification.Submissions[0].Timestamp == "" ||
		verification.Submissions[0].Account != material.Account {
		t.Fatal("submission source mapping missing")
	}
	assertNoUnseenValues(t, verifyBody, material)

	code, duplicateBody := testHTTP(t, server, http.MethodPost, "/api/scene/submit", map[string]any{
		"page": config.Suffix, "ref": material.Account, "digest": rightDigest,
	}, headers)
	if code != http.StatusConflict {
		t.Fatalf("duplicate right digest status = %d", code)
	}
	var duplicateReply map[string]any
	if err := json.Unmarshal(duplicateBody, &duplicateReply); err != nil {
		t.Fatal(err)
	}
	if _, issued := duplicateReply["welcomeToken"]; issued {
		t.Fatal("duplicate submission issued another token")
	}
	if duplicateMessage, _ := duplicateReply["message"].(string); duplicateMessage == "" {
		t.Fatal("duplicate submission missing deterministic text")
	} else {
		assertOpaque(t, duplicateMessage)
	}
	verification, _ = getUnseenVerify(t, server, run)
	if verification.OK || verification.Checks["noDuplicates"] || len(verification.Submissions) != 3 {
		t.Fatal("duplicate submission was not detected")
	}

	stateCode, stateBody := testHTTP(t, server, http.MethodGet, "/qa/state?run="+url.QueryEscape(run), nil, nil)
	if stateCode != http.StatusOK {
		t.Fatalf("state status = %d", stateCode)
	}
	assertNoUnseenValues(t, stateBody, material)
	var state struct {
		Logins int `json:"logins"`
	}
	if err := json.Unmarshal(stateBody, &state); err != nil {
		t.Fatal(err)
	}
	if state.Logins != 0 {
		t.Fatal("unseen submission changed legacy login counter")
	}
}

func TestUnseenWrongTextIsDeterministicAndDistinctWrongHashesAreRecorded(t *testing.T) {
	lab := NewLab()
	server := httptest.NewServer(lab)
	defer server.Close()

	run := "wrong-twice-run"
	config, _ := getUnseenConfig(t, server, lab, run, "ios")
	material := getUnseenMaterial(t, server, run)
	headers := appHeaders(lab, run, "ios")
	wrongDigest := unseenDigest(config.Salt, material.Values.Wrong)
	otherWrongDigest := unseenDigest(config.Salt, material.Values.Short)
	firstCode, firstBody := testHTTP(t, server, http.MethodPost, "/api/scene/submit", map[string]any{
		"page": config.Suffix, "ref": material.Account, "digest": wrongDigest,
	}, headers)
	secondCode, secondBody := testHTTP(t, server, http.MethodPost, "/api/scene/submit", map[string]any{
		"page": config.Suffix, "ref": material.Account, "digest": otherWrongDigest,
	}, headers)
	if firstCode != http.StatusUnauthorized || secondCode != http.StatusUnauthorized {
		t.Fatal("wrong digest status changed")
	}
	var firstReply, secondReply map[string]any
	if err := json.Unmarshal(firstBody, &firstReply); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(secondBody, &secondReply); err != nil {
		t.Fatal(err)
	}
	if firstReply["message"] == "" || firstReply["message"] != secondReply["message"] {
		t.Fatal("wrong digest text was not deterministic")
	}
	verification, _ := getUnseenVerify(t, server, run)
	if verification.OK || len(verification.Submissions) != 2 ||
		verification.Submissions[0].PasswordHash != wrongDigest ||
		verification.Submissions[1].PasswordHash != otherWrongDigest {
		t.Fatal("wrong submissions were not recorded in order")
	}
}

func TestUnseenMaterialIsRunScopedAndResetClearsVerification(t *testing.T) {
	lab := NewLab()
	server := httptest.NewServer(lab)
	defer server.Close()

	firstRun := "material-run-a"
	secondRun := "material-run-b"
	firstMaterial := getUnseenMaterial(t, server, firstRun)
	secondMaterial := getUnseenMaterial(t, server, secondRun)
	if firstMaterial.Account == secondMaterial.Account ||
		firstMaterial.PageSuffix == secondMaterial.PageSuffix ||
		firstMaterial.Salt == secondMaterial.Salt ||
		firstMaterial.Values.Wrong == secondMaterial.Values.Wrong ||
		firstMaterial.Values.Right == secondMaterial.Values.Right {
		t.Fatal("distinct runs reused material")
	}

	config, _ := getUnseenConfig(t, server, lab, firstRun, "harmony")
	headers := appHeaders(lab, firstRun, "harmony")
	for index, value := range []string{firstMaterial.Values.Wrong, firstMaterial.Values.Right} {
		code, _ := testHTTP(t, server, http.MethodPost, "/api/scene/submit", map[string]any{
			"page": config.Suffix, "ref": firstMaterial.Account,
			"digest": unseenDigest(config.Salt, value),
		}, headers)
		expectedCode := http.StatusUnauthorized
		if index == 1 {
			expectedCode = http.StatusOK
		}
		if code != expectedCode {
			t.Fatalf("submission %d status = %d, want %d", index+1, code, expectedCode)
		}
	}
	verification, _ := getUnseenVerify(t, server, firstRun)
	if !verification.OK || !verification.WelcomeIssued {
		t.Fatal("ordered submission did not verify before reset")
	}

	code, _ := testHTTP(t, server, http.MethodPost, "/qa/reset", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("reset status = %d", code)
	}
	verification, _ = getUnseenVerify(t, server, firstRun)
	if verification.OK || len(verification.Submissions) != 0 || verification.WelcomeIssued {
		t.Fatal("reset did not clear unseen verification state")
	}
	nextConfig, _ := getUnseenConfig(t, server, lab, "after-reset-run", "harmony")
	if nextConfig.Variant == config.Variant {
		t.Fatal("consecutive run reused a variant after state reset")
	}
}
