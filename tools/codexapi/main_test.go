// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func testPNGDataURL() (string, []byte) {
	raw := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x01, 0x02, 0x03}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw), raw
}

func argValue(args []string, flagName string) (string, bool) {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == flagName {
			return args[i+1], true
		}
	}
	return "", false
}

func TestModelsAndCORS(t *testing.T) {
	srv := NewServer(Config{Bin: "mock-codex"}, nil, quietLogger())
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	for _, path := range []string{"/v1/models", "/models"} {
		t.Run(path, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			req.Header.Set("Origin", "http://127.0.0.1:8080")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("do request: %v", err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "http://127.0.0.1:8080" {
				t.Fatalf("allow-origin = %q, want loopback origin", got)
			}
			if got := resp.Header.Get("Access-Control-Allow-Headers"); got != "Authorization, Content-Type" {
				t.Fatalf("allow-headers = %q", got)
			}
			if got := resp.Header.Get("Access-Control-Allow-Methods"); got != "GET, POST, OPTIONS" {
				t.Fatalf("allow-methods = %q", got)
			}
			var got modelListResponse
			if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if got.Object != "list" {
				t.Fatalf("object = %q, want list", got.Object)
			}
			ids := make([]string, len(got.Data))
			for i, m := range got.Data {
				ids[i] = m.ID
			}
			if !slices.Equal(ids, availableModels) {
				t.Fatalf("models = %v, want %v", ids, availableModels)
			}
		})
	}
}

func TestOptionsPreflightAndHealth(t *testing.T) {
	srv := NewServer(Config{Bin: "mock-codex"}, nil, quietLogger())
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	req, err := http.NewRequest(http.MethodOptions, ts.URL+"/v1/chat/completions", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Origin", "http://localhost:3000")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("allow-origin = %q, want http://localhost:3000", got)
	}

	hResp, err := http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatalf("healthz: %v", err)
	}
	defer hResp.Body.Close()
	if hResp.StatusCode != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", hResp.StatusCode)
	}
	var health map[string]bool
	if err := json.NewDecoder(hResp.Body).Decode(&health); err != nil {
		t.Fatalf("decode healthz: %v", err)
	}
	if !health["ok"] {
		t.Fatalf("healthz ok = false, want true")
	}
}

type completionCase struct {
	name          string
	path          string
	forceEffort   string
	body          string
	wantModel     string
	wantEffort    string
	wantSchema    bool
	wantImage     bool
	wantPromptHas []string
	runnerStdout  string
	writeOutFile  string
	wantContent   string
}

func newJSONPost(target string, body io.Reader) *http.Request {
	req := httptest.NewRequest(http.MethodPost, target, body)
	req.Host = "127.0.0.1:8099"
	req.Header.Set("Content-Type", "application/json")
	return req
}

func assertCompletionCase(t *testing.T, tc completionCase, wantSchema string, wantImgBytes []byte) {
	t.Helper()
	var gotArgs []string
	var gotPrompt, tempDir string
	runner := func(_ context.Context, bin string, args []string, prompt string) (RunResult, error) {
		if bin != "mock-codex" {
			t.Fatalf("bin = %q, want mock-codex", bin)
		}
		gotArgs = append([]string(nil), args...)
		gotPrompt = prompt
		outPath, ok := argValue(args, "-o")
		if !ok {
			t.Fatalf("missing -o in args: %v", args)
		}
		tempDir = filepath.Dir(outPath)
		assertTempArtifacts(t, args, tc.wantSchema, wantSchema, tc.wantImage, wantImgBytes)
		if tc.writeOutFile != "" {
			if err := os.WriteFile(outPath, []byte(tc.writeOutFile), 0o600); err != nil {
				t.Fatalf("write outPath: %v", err)
			}
		}
		return RunResult{Stdout: tc.runnerStdout}, nil
	}

	srv := NewServer(Config{Bin: "mock-codex", ForceEffort: tc.forceEffort}, runner, quietLogger())
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newJSONPost(tc.path, strings.NewReader(tc.body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	assertExecArgs(t, gotArgs, tc.wantModel, tc.wantEffort)
	for _, sub := range tc.wantPromptHas {
		if !strings.Contains(gotPrompt, sub) {
			t.Fatalf("prompt missing %q; prompt:\n%s", sub, gotPrompt)
		}
	}
	if _, err := os.Stat(tempDir); !os.IsNotExist(err) {
		t.Fatalf("temp dir %q was not cleaned up (err=%v)", tempDir, err)
	}
	var resp chatCompletionResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !strings.HasPrefix(resp.ID, "chatcmpl-") || resp.Object != "chat.completion" || resp.Model != tc.wantModel {
		t.Fatalf("unexpected response metadata: %+v", resp)
	}
	if len(resp.Choices) != 1 || resp.Choices[0].Message.Content != tc.wantContent || resp.Choices[0].FinishReason != "stop" || resp.Choices[0].Message.Role != "assistant" {
		t.Fatalf("unexpected choices: %+v", resp.Choices)
	}
}

func assertTempArtifacts(t *testing.T, args []string, wantSchema bool, schemaJSON string, wantImage bool, wantImgBytes []byte) {
	t.Helper()
	if wantSchema {
		schemaPath, ok := argValue(args, "--output-schema")
		if !ok {
			t.Fatalf("missing --output-schema in args: %v", args)
		}
		got, err := os.ReadFile(schemaPath)
		if err != nil || string(bytes.TrimSpace(got)) != schemaJSON {
			t.Fatalf("schema file err=%v content=%s want=%s", err, got, schemaJSON)
		}
	} else if slices.Contains(args, "--output-schema") {
		t.Fatalf("unexpected --output-schema in args: %v", args)
	}
	if wantImage {
		imgPath, ok := argValue(args, "-i")
		if !ok || filepath.Ext(imgPath) != ".png" {
			t.Fatalf("missing or wrong ext -i in args: %v", args)
		}
		got, err := os.ReadFile(imgPath)
		if err != nil || !bytes.Equal(got, wantImgBytes) {
			t.Fatalf("image file err=%v mismatch", err)
		}
	} else if slices.Contains(args, "-i") {
		t.Fatalf("unexpected -i in args: %v", args)
	}
}

func assertExecArgs(t *testing.T, args []string, wantModel, wantEffort string) {
	t.Helper()
	for _, want := range []string{"exec", "--ephemeral", "--skip-git-repo-check", "-s", "read-only"} {
		if !slices.Contains(args, want) {
			t.Fatalf("missing arg %q in %v", want, args)
		}
	}
	if args[len(args)-1] != "-" {
		t.Fatalf("last arg = %q, want -", args[len(args)-1])
	}
	if got, _ := argValue(args, "-m"); got != wantModel {
		t.Fatalf("-m = %q, want %q", got, wantModel)
	}
	if got, _ := argValue(args, "-c"); got != "model_reasoning_effort="+wantEffort {
		t.Fatalf("-c = %q, want model_reasoning_effort=%s", got, wantEffort)
	}
}

func TestChatCompletionsArgsAndCleanup(t *testing.T) {
	imgURL, wantImgBytes := testPNGDataURL()
	wantSchema := `{"type":"object","properties":{"total":{"type":"integer"}},"required":["total"]}`
	tests := []completionCase{
		{
			name:          "string content with json_object",
			path:          "/v1/chat/completions",
			body:          `{"model":"gpt-6.2-sol","reasoning_effort":"high","response_format":{"type":"json_object"},"messages":[{"role":"system","content":"Be concise."},{"role":"user","content":"Summarize balance."},{"role":"assistant","content":"Okay."},{"role":"user","content":"Give JSON."}]}`,
			wantModel:     "gpt-6.2-sol",
			wantEffort:    "high",
			wantPromptHas: []string{"Be concise.", "User:\nSummarize balance.", "Assistant:\nOkay.", "User:\nGive JSON.", "valid JSON only"},
			writeOutFile:  `{"ok":true}`,
			wantContent:   `{"ok":true}`,
		},
		{
			name:          "multipart image json_schema and force-effort override",
			path:          "/chat/completions",
			forceEffort:   "medium",
			body:          `{"model":"","reasoning_effort":"low","response_format":{"type":"json_schema","json_schema":{"name":"receipt","schema":` + wantSchema + `}},"messages":[{"role":"system","content":"Extract totals."},{"role":"user","content":[{"type":"text","text":"Read this receipt."},{"type":"image_url","image_url":{"url":"` + imgURL + `"}}]}]}`,
			wantModel:     defaultModel,
			wantEffort:    "medium",
			wantSchema:    true,
			wantImage:     true,
			wantPromptHas: []string{"Extract totals.", "Read this receipt."},
			runnerStdout:  `{"total":42}`,
			wantContent:   `{"total":42}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertCompletionCase(t, tc, wantSchema, wantImgBytes)
		})
	}
}

func TestChatCompletionsFileParts(t *testing.T) {
	csvText := "date,description,amount\n2026-12-01,Coffee,-4.50"
	csvDataURL := "data:text/csv;charset=utf-8;base64," + base64.StdEncoding.EncodeToString([]byte(csvText))
	imgDataURL, wantImg := testPNGDataURL()
	pdfBytes := []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n%%EOF\n")
	pdfDataURL := "data:application/pdf;base64," + base64.StdEncoding.EncodeToString(pdfBytes)

	tests := []struct {
		name      string
		filename  string
		fileData  string
		wantImg   bool
		wantDir   bool
		wantSub   []string
		checkFile func(t *testing.T, dir string, args []string)
	}{
		{
			name:     "csv data URI embedded in prompt",
			filename: "statement.csv",
			fileData: csvDataURL,
			wantSub:  []string{"--- File: statement.csv ---", csvText, "--- End file ---"},
		},
		{
			name:     "plain text csv embedded without base64",
			filename: "pasted.csv",
			fileData: csvText,
			wantSub:  []string{"--- File: pasted.csv ---", csvText, "--- End file ---"},
		},
		{
			name:     "raw base64 ofx embedded in prompt",
			filename: "bank.ofx",
			fileData: base64.StdEncoding.EncodeToString([]byte("<OFX><TRNAMT>-12.34</OFX>")),
			wantSub:  []string{"--- File: bank.ofx ---", "<OFX><TRNAMT>-12.34</OFX>", "--- End file ---"},
		},
		{
			name:     "image file passed via -i",
			filename: "receipt.png",
			fileData: imgDataURL,
			wantImg:  true,
			checkFile: func(t *testing.T, _ string, args []string) {
				imgPath, ok := argValue(args, "-i")
				if !ok || filepath.Ext(imgPath) != ".png" {
					t.Fatalf("expected -i .png, got args: %v", args)
				}
				got, err := os.ReadFile(imgPath)
				if err != nil || !bytes.Equal(got, wantImg) {
					t.Fatalf("image mismatch err=%v", err)
				}
			},
		},
		{
			name:     "pdf file saved safely and passed via --add-dir",
			filename: "../../statement.pdf",
			fileData: pdfDataURL,
			wantDir:  true,
			wantSub:  []string{"Attached file: statement.pdf (saved at ", "file-1-statement.pdf"},
			checkFile: func(t *testing.T, dir string, args []string) {
				addDir, ok := argValue(args, "--add-dir")
				if !ok || addDir != dir {
					t.Fatalf("--add-dir = %q, want %q", addDir, dir)
				}
				got, err := os.ReadFile(filepath.Join(dir, "file-1-statement.pdf"))
				if err != nil || !bytes.Equal(got, pdfBytes) {
					t.Fatalf("pdf file err=%v mismatch", err)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runFilePartCase(t, tc.filename, tc.fileData, tc.wantImg, tc.wantDir, tc.wantSub, tc.checkFile)
		})
	}
}

func runFilePartCase(t *testing.T, filename, fileData string, wantImg, wantDir bool, wantSub []string, check func(*testing.T, string, []string)) {
	t.Helper()
	var gotArgs []string
	var gotPrompt, tempDir string
	runner := func(_ context.Context, _ string, args []string, prompt string) (RunResult, error) {
		gotArgs = append([]string(nil), args...)
		gotPrompt = prompt
		outPath, _ := argValue(args, "-o")
		tempDir = filepath.Dir(outPath)
		if check != nil {
			check(t, tempDir, args)
		}
		return RunResult{Stdout: `{"ok":true}`}, nil
	}
	payload, err := json.Marshal(map[string]any{
		"messages": []any{map[string]any{
			"role": "user",
			"content": []any{
				map[string]any{"type": "file", "file": map[string]string{"filename": filename, "file_data": fileData}},
				map[string]any{"type": "text", "text": "Extract transactions."},
			},
		}},
	})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	rec := httptest.NewRecorder()
	NewServer(Config{Bin: "mock-codex"}, runner, quietLogger()).Handler().ServeHTTP(rec, newJSONPost("/v1/chat/completions", bytes.NewReader(payload)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	if slices.Contains(gotArgs, "-i") != wantImg {
		t.Fatalf("-i presence = %v, want %v; args = %v", !wantImg, wantImg, gotArgs)
	}
	if slices.Contains(gotArgs, "--add-dir") != wantDir {
		t.Fatalf("--add-dir presence = %v, want %v; args = %v", !wantDir, wantDir, gotArgs)
	}
	for _, sub := range wantSub {
		if !strings.Contains(gotPrompt, sub) {
			t.Fatalf("prompt missing %q;\nprompt:\n%s", sub, gotPrompt)
		}
	}
	if _, err := os.Stat(tempDir); !os.IsNotExist(err) {
		t.Fatalf("temp dir %q not cleaned up (err=%v)", tempDir, err)
	}
}

func TestChatCompletionsRunnerError(t *testing.T) {
	runner := func(_ context.Context, _ string, _ []string, _ string) (RunResult, error) {
		return RunResult{Stderr: "auth expired"}, errors.New("exit status 1")
	}
	srv := NewServer(Config{Bin: "mock-codex"}, runner, quietLogger())
	rec := httptest.NewRecorder()
	req := newJSONPost("/v1/chat/completions", strings.NewReader(`{
		"messages": [{"role": "user", "content": "hi"}]
	}`))
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
	var resp errorResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if resp.Error.Type != "server_error" || !strings.Contains(resp.Error.Message, "auth expired") {
		t.Fatalf("unexpected error payload: %+v", resp)
	}
}

func TestLoopbackValidation(t *testing.T) {
	for _, tc := range []struct {
		addr    string
		wantErr bool
	}{
		{"127.0.0.1:8099", false},
		{"[::1]:8099", false},
		{"localhost:8099", false},
		{"0.0.0.0:8099", true},
		{"192.168.1.5:8099", true},
	} {
		err := validateLoopbackAddr(tc.addr)
		if (err != nil) != tc.wantErr {
			t.Errorf("validateLoopbackAddr(%q) err=%v, wantErr=%v", tc.addr, err, tc.wantErr)
		}
	}

	if isLoopbackOrigin("https://evil.example") {
		t.Error("expected non-loopback origin to be rejected")
	}
	if isLoopbackOrigin("http://localhost.evil.example") {
		t.Error("expected lookalike origin to be rejected")
	}
}

func TestRejectsCrossSiteRequests(t *testing.T) {
	srv := NewServer(Config{Bin: "mock-codex"}, func(_ context.Context, _ string, _ []string, _ string) (RunResult, error) {
		return RunResult{Stdout: "ok"}, nil
	}, quietLogger())
	h := srv.Handler()
	validBody := `{"messages":[{"role":"user","content":"hi"}]}`

	cases := []struct {
		name        string
		method      string
		target      string
		host        string
		origin      string
		contentType string
		body        string
		wantStatus  int
	}{
		{"foreign host on GET", http.MethodGet, "/healthz", "evil.example", "", "", "", http.StatusForbidden},
		{"foreign host on POST", http.MethodPost, "/v1/chat/completions", "evil.example:8099", "", "application/json", validBody, http.StatusForbidden},
		{"foreign origin on GET", http.MethodGet, "/v1/models", "127.0.0.1:8099", "https://evil.example", "", "", http.StatusForbidden},
		{"foreign origin on POST", http.MethodPost, "/v1/chat/completions", "127.0.0.1:8099", "https://evil.example", "application/json", validBody, http.StatusForbidden},
		{"foreign origin on OPTIONS", http.MethodOptions, "/v1/chat/completions", "127.0.0.1:8099", "https://evil.example", "", "", http.StatusForbidden},
		{"text/plain POST rejected", http.MethodPost, "/v1/chat/completions", "127.0.0.1:8099", "", "text/plain", validBody, http.StatusUnsupportedMediaType},
		{"missing content-type POST rejected", http.MethodPost, "/v1/chat/completions", "127.0.0.1:8099", "", "", validBody, http.StatusUnsupportedMediaType},
		{"valid loopback JSON POST", http.MethodPost, "/v1/chat/completions", "127.0.0.1:8099", "http://127.0.0.1:8080", "application/json; charset=utf-8", validBody, http.StatusOK},
		{"valid localhost host POST without origin", http.MethodPost, "/chat/completions", "localhost:8099", "", "application/json", validBody, http.StatusOK},
		{"valid ipv6 loopback host GET", http.MethodGet, "/healthz", "[::1]:8099", "http://[::1]:3000", "", "", http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var body io.Reader
			if tc.body != "" {
				body = strings.NewReader(tc.body)
			}
			req := httptest.NewRequest(tc.method, tc.target, body)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}
