// SPDX-License-Identifier: MIT

// Command codexapi exposes a local-only OpenAI-compatible HTTP API backed by
// the installed codex CLI ("codex exec") so CashFlux's Settings -> AI custom
// endpoint (http://127.0.0.1:8099/v1) can run Smart+ imports and chat locally
// using codex CLI auth.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	defaultListenAddr = "127.0.0.1:8099"
	defaultModel      = "gpt-6.1-terra"
	defaultEffort     = "medium"
	maxRequestBytes   = 32 << 20
	maxErrorBytes     = 2048
)

var availableModels = []string{"gpt-6.1-terra", "gpt-6.2-sol", "gpt-6.2-astra", "gpt-6-luna"}

// Config configures the local codexapi HTTP server.
type Config struct {
	Addr, Bin, DefaultModel, DefaultEffort, ForceEffort string
}

// RunResult holds the stdout and stderr returned by a codex exec invocation.
type RunResult struct{ Stdout, Stderr string }

// Runner invokes the codex CLI with args and prompt written to stdin.
type Runner func(ctx context.Context, bin string, args []string, prompt string) (RunResult, error)

// Server serves OpenAI-compatible endpoints backed by Runner.
type Server struct {
	cfg    Config
	runner Runner
	logger *slog.Logger
	now    func() time.Time
}

type chatCompletionRequest struct {
	Model           string          `json:"model"`
	Messages        []chatMessage   `json:"messages"`
	ReasoningEffort string          `json:"reasoning_effort"`
	ResponseFormat  *responseFormat `json:"response_format"`
}

type chatMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type contentPart struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	ImageURL *struct {
		URL string `json:"url"`
	} `json:"image_url"`
	File *fileAttachment `json:"file"`
}

type responseFormat struct {
	Type       string `json:"type"`
	JSONSchema *struct {
		Name   string          `json:"name"`
		Schema json.RawMessage `json:"schema"`
	} `json:"json_schema"`
}

type modelEntry struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}

type modelListResponse struct {
	Object string       `json:"object"`
	Data   []modelEntry `json:"data"`
}

type completionChoice struct {
	Index   int `json:"index"`
	Message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"message"`
	FinishReason string `json:"finish_reason"`
}

type completionUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type chatCompletionResponse struct {
	ID      string             `json:"id"`
	Object  string             `json:"object"`
	Created int64              `json:"created"`
	Model   string             `json:"model"`
	Choices []completionChoice `json:"choices"`
	Usage   completionUsage    `json:"usage"`
}

type errorResponse struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

type httpError struct {
	status           int
	errType, message string
}

func (e *httpError) Error() string { return e.message }

// NewServer constructs a Server using cfg, runner, and logger.
func NewServer(cfg Config, runner Runner, logger *slog.Logger) *Server {
	if cfg.DefaultModel == "" {
		cfg.DefaultModel = defaultModel
	}
	if cfg.DefaultEffort == "" {
		cfg.DefaultEffort = defaultEffort
	}
	if runner == nil {
		runner = runCodexCLI
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{cfg: cfg, runner: runner, logger: logger, now: time.Now}
}

// Handler returns the HTTP handler with loopback CORS middleware applied.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /v1/models", s.handleModels)
	mux.HandleFunc("GET /models", s.handleModels)
	mux.HandleFunc("POST /v1/chat/completions", s.handleChatCompletions)
	mux.HandleFunc("POST /chat/completions", s.handleChatCompletions)
	return corsMiddleware(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleModels(w http.ResponseWriter, _ *http.Request) {
	now, entries := s.now().Unix(), make([]modelEntry, len(availableModels))
	for i, id := range availableModels {
		entries[i] = modelEntry{ID: id, Object: "model", Created: now, OwnedBy: "codex-cli"}
	}
	writeJSON(w, http.StatusOK, modelListResponse{Object: "list", Data: entries})
}

func (s *Server) handleChatCompletions(w http.ResponseWriter, r *http.Request) {
	start := s.now()
	req, err := decodeChatRequest(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = s.cfg.DefaultModel
	}
	effort := s.resolveEffort(req.ReasoningEffort)
	dir, err := os.MkdirTemp("", "codexapi-*")
	if err != nil {
		s.logger.Error("create temp dir failed", "err", err)
		writeError(w, http.StatusInternalServerError, "server_error", "failed to create temp directory")
		return
	}
	defer os.RemoveAll(dir)

	prep, err := buildPromptAndImages(req, dir)
	if err != nil {
		writeHTTPOrServerError(w, err)
		return
	}
	schemaPath, err := writeSchemaFile(req.ResponseFormat, dir)
	if err != nil {
		writeHTTPOrServerError(w, err)
		return
	}
	outPath := filepath.Join(dir, "output.txt")
	args := buildExecArgs(model, effort, outPath, schemaPath, prep.imgPaths, prep.addDir, dir)
	res, err := s.runner(r.Context(), s.cfg.Bin, args, prep.prompt)
	elapsedMs := s.now().Sub(start).Milliseconds()
	if err != nil {
		msg := formatRunnerError(err, res.Stderr)
		s.logger.Info("chat completion failed", "model", model, "effort", effort, "images", len(prep.imgPaths), "add_dir", prep.addDir, "status", http.StatusBadGateway, "duration_ms", elapsedMs, "err", msg)
		writeError(w, http.StatusBadGateway, "server_error", msg)
		return
	}
	content := readCompletionOutput(outPath, res.Stdout)
	s.logger.Info("chat completion ok", "model", model, "effort", effort, "images", len(prep.imgPaths), "add_dir", prep.addDir, "schema", schemaPath != "", "status", http.StatusOK, "duration_ms", elapsedMs, "bytes", len(content))
	choice := completionChoice{Index: 0, FinishReason: "stop"}
	choice.Message.Role = "assistant"
	choice.Message.Content = content
	writeJSON(w, http.StatusOK, chatCompletionResponse{
		ID: newCompletionID(), Object: "chat.completion", Created: s.now().Unix(),
		Model: model, Choices: []completionChoice{choice},
	})
}

func (s *Server) resolveEffort(requested string) string {
	if forced := strings.TrimSpace(s.cfg.ForceEffort); forced != "" {
		return forced
	}
	if req := strings.TrimSpace(requested); req != "" {
		return req
	}
	return s.cfg.DefaultEffort
}

func decodeChatRequest(body io.ReadCloser) (chatCompletionRequest, error) {
	defer body.Close()
	raw, err := io.ReadAll(io.LimitReader(body, maxRequestBytes+1))
	if err != nil {
		return chatCompletionRequest{}, fmt.Errorf("read request body: %w", err)
	}
	if len(raw) > maxRequestBytes {
		return chatCompletionRequest{}, errors.New("request body too large")
	}
	var req chatCompletionRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return chatCompletionRequest{}, fmt.Errorf("invalid JSON request: %w", err)
	}
	if len(req.Messages) == 0 {
		return chatCompletionRequest{}, errors.New("messages must not be empty")
	}
	return req, nil
}

func buildPromptAndImages(req chatCompletionRequest, dir string) (preparedRequest, error) {
	var systemParts, turns []string
	col := &partCollector{dir: dir}
	for i, msg := range req.Messages {
		text, err := parseMessageContent(msg.Content, col)
		if err != nil {
			return preparedRequest{}, &httpError{status: http.StatusBadRequest, errType: "invalid_request_error", message: fmt.Sprintf("message %d: %s", i, err)}
		}
		if text == "" {
			continue
		}
		if role := strings.ToLower(strings.TrimSpace(msg.Role)); role == "system" || role == "developer" {
			systemParts = append(systemParts, text)
		} else {
			turns = append(turns, roleLabel(role)+":\n"+text)
		}
	}
	var b strings.Builder
	if len(systemParts) > 0 {
		b.WriteString("System instructions:\n" + strings.Join(systemParts, "\n\n") + "\n\n")
	}
	if len(turns) > 0 {
		b.WriteString(strings.Join(turns, "\n\n"))
	}
	if req.ResponseFormat != nil && req.ResponseFormat.Type == "json_object" {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("Respond with valid JSON only. Do not wrap the response in markdown code fences.")
	}
	return preparedRequest{prompt: strings.TrimSpace(b.String()), imgPaths: col.imgs, addDir: col.addDir}, nil
}

func parseMessageContent(raw json.RawMessage, col *partCollector) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", nil
	}
	if trimmed[0] == '"' {
		var s string
		return s, json.Unmarshal(trimmed, &s)
	}
	if trimmed[0] != '[' {
		return "", errors.New("content must be a string or an array of parts")
	}
	var parts []contentPart
	if err := json.Unmarshal(trimmed, &parts); err != nil {
		return "", fmt.Errorf("invalid content parts: %w", err)
	}
	return extractParts(parts, col)
}

func extractParts(parts []contentPart, col *partCollector) (string, error) {
	start := len(col.texts)
	for _, p := range parts {
		switch p.Type {
		case "text":
			if p.Text != "" {
				col.texts = append(col.texts, p.Text)
			}
		case "image_url":
			if p.ImageURL == nil || strings.TrimSpace(p.ImageURL.URL) == "" {
				return "", errors.New("image_url part missing url")
			}
			data, ext, err := decodeDataImageURL(p.ImageURL.URL)
			if err != nil {
				return "", err
			}
			if err := col.writeImage(data, ext); err != nil {
				return "", err
			}
		case "file":
			if err := col.addFile(p.File); err != nil {
				return "", err
			}
		default:
			return "", fmt.Errorf("unsupported content part type %q", p.Type)
		}
	}
	return strings.Join(col.texts[start:], "\n"), nil
}

func decodeDataImageURL(raw string) ([]byte, string, error) {
	meta, payload, ok := strings.Cut(strings.TrimPrefix(raw, "data:"), ",")
	if !strings.HasPrefix(raw, "data:") || !ok || !strings.HasPrefix(meta, "image/") || !strings.HasSuffix(meta, ";base64") {
		return nil, "", errors.New("image_url must be data:image/<type>;base64,...")
	}
	ext := imageExtension(strings.TrimSuffix(strings.TrimPrefix(meta, "image/"), ";base64"))
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return nil, "", fmt.Errorf("decode base64 image: %w", err)
	}
	return data, ext, nil
}

func imageExtension(subtype string) string {
	switch strings.ToLower(strings.TrimSpace(subtype)) {
	case "jpeg", "jpg":
		return ".jpg"
	case "png", "webp", "gif":
		return "." + strings.ToLower(strings.TrimSpace(subtype))
	case "svg+xml":
		return ".svg"
	}
	var clean strings.Builder
	for _, r := range strings.ToLower(subtype) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			clean.WriteRune(r)
		}
	}
	if clean.Len() == 0 {
		return ".bin"
	}
	return "." + clean.String()
}

func writeSchemaFile(rf *responseFormat, dir string) (string, error) {
	if rf == nil || rf.Type != "json_schema" || rf.JSONSchema == nil {
		return "", nil
	}
	schema := bytes.TrimSpace(rf.JSONSchema.Schema)
	if len(schema) == 0 || bytes.Equal(schema, []byte("null")) {
		return "", nil
	}
	p := filepath.Join(dir, "schema.json")
	if err := os.WriteFile(p, schema, 0o600); err != nil {
		return "", fmt.Errorf("write schema temp file: %w", err)
	}
	return p, nil
}

func buildExecArgs(model, effort, outPath, schemaPath string, imgPaths []string, addDir bool, dir string) []string {
	args := []string{"exec", "--ephemeral", "--skip-git-repo-check", "-s", "read-only", "-m", model, "-c", "model_reasoning_effort=" + effort, "-o", outPath}
	if addDir {
		args = append(args, "--add-dir", dir)
	}
	if schemaPath != "" {
		args = append(args, "--output-schema", schemaPath)
	}
	for _, img := range imgPaths {
		args = append(args, "-i", img)
	}
	return append(args, "-")
}

func runCodexCLI(ctx context.Context, bin string, args []string, prompt string) (RunResult, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = strings.NewReader(prompt)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return RunResult{Stdout: stdout.String(), Stderr: stderr.String()}, err
}

func readCompletionOutput(outPath, stdout string) string {
	if data, err := os.ReadFile(outPath); err == nil {
		if text := strings.TrimSpace(string(data)); text != "" {
			return text
		}
	}
	return strings.TrimSpace(stdout)
}

func formatRunnerError(err error, stderr string) string {
	msg := strings.TrimSpace(stderr)
	if msg == "" {
		msg = err.Error()
	}
	if len(msg) > maxErrorBytes {
		msg = msg[:maxErrorBytes] + "..."
	}
	return "codex exec failed: " + msg
}

func roleLabel(role string) string {
	switch role {
	case "", "user":
		return "User"
	case "assistant":
		return "Assistant"
	case "tool":
		return "Tool"
	default:
		return strings.ToUpper(role[:1]) + role[1:]
	}
}

func newCompletionID() string {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano())
	}
	return "chatcmpl-" + hex.EncodeToString(buf[:])
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackHost(r.Host) {
			writeError(w, http.StatusForbidden, "invalid_request_error", "forbidden host")
			return
		}
		origin := r.Header.Get("Origin")
		if origin != "" {
			if !isLoopbackOrigin(origin) {
				writeError(w, http.StatusForbidden, "invalid_request_error", "forbidden origin")
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodPost {
			mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mediaType != "application/json" {
				writeError(w, http.StatusUnsupportedMediaType, "invalid_request_error", "Content-Type must be application/json")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isLoopbackHost(hostport string) bool {
	host := strings.TrimSpace(hostport)
	if host == "" {
		return false
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	return strings.EqualFold(host, "localhost") || host == "127.0.0.1" || host == "::1"
}

func isLoopbackOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if origin == "" || err != nil || u.Scheme != "http" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return false
	}
	host := u.Hostname()
	return strings.EqualFold(host, "localhost") || host == "127.0.0.1" || host == "::1"
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, errType, message string) {
	var body errorResponse
	body.Error.Message, body.Error.Type = message, errType
	writeJSON(w, status, body)
}

func writeHTTPOrServerError(w http.ResponseWriter, err error) {
	var he *httpError
	if errors.As(err, &he) {
		writeError(w, he.status, he.errType, he.message)
		return
	}
	writeError(w, http.StatusInternalServerError, "server_error", err.Error())
}

func validateLoopbackAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("parse listen address %q: %w", addr, err)
	}
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("refusing non-loopback address %q (use 127.0.0.1, ::1, or localhost)", addr)
}

func detectCodexBin(explicit string) (string, error) {
	if p := strings.TrimSpace(explicit); p != "" {
		return p, nil
	}
	if p := strings.TrimSpace(os.Getenv("CODEX_BIN")); p != "" {
		return p, nil
	}
	if p, err := exec.LookPath("codex"); err == nil {
		return p, nil
	}
	if runtime.GOOS == "windows" {
		if p := findWindowsCodexBin(os.Getenv("APPDATA")); p != "" {
			return p, nil
		}
	}
	return "", errors.New("codex binary not found; set -bin or CODEX_BIN")
}

func findWindowsCodexBin(appData string) string {
	if strings.TrimSpace(appData) == "" {
		return ""
	}
	pattern := filepath.Join(appData, "npm", "node_modules", "@agentclientprotocol", "codex-acp", "node_modules", "@openai", "codex-win32-*", "vendor", "*", "bin", "codex.exe")
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return ""
	}
	archHint := "codex-win32-" + runtime.GOARCH
	if runtime.GOARCH == "amd64" {
		archHint = "codex-win32-x64"
	}
	for _, m := range matches {
		if strings.Contains(strings.ToLower(m), archHint) {
			return m
		}
	}
	return matches[0]
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func main() {
	var cfg Config
	flag.StringVar(&cfg.Addr, "addr", envOrDefault("CODEXAPI_ADDR", defaultListenAddr), "loopback listen address")
	flag.StringVar(&cfg.Bin, "bin", envOrDefault("CODEX_BIN", ""), "path to codex binary (auto-detected if empty)")
	flag.StringVar(&cfg.DefaultModel, "default-model", defaultModel, "default model when request omits model")
	flag.StringVar(&cfg.DefaultEffort, "default-effort", envOrDefault("CODEXAPI_EFFORT", defaultEffort), "default reasoning effort")
	flag.StringVar(&cfg.ForceEffort, "force-effort", "", "override incoming reasoning_effort when non-empty")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := validateLoopbackAddr(cfg.Addr); err != nil {
		logger.Error("invalid listen address", "err", err)
		os.Exit(1)
	}
	bin, err := detectCodexBin(cfg.Bin)
	if err != nil {
		logger.Error("codex binary lookup failed", "err", err)
		os.Exit(1)
	}
	cfg.Bin = bin

	httpSrv := &http.Server{
		Addr: cfg.Addr, Handler: NewServer(cfg, runCodexCLI, logger).Handler(),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
	}
	logger.Info("codexapi listening", "addr", cfg.Addr, "bin", cfg.Bin, "default_model", cfg.DefaultModel, "default_effort", cfg.DefaultEffort, "force_effort", cfg.ForceEffort)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("server exited", "err", err)
		os.Exit(1)
	}
}
