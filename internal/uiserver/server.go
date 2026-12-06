package uiserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"mobius/pkg/workbench"
)

const maxJSONBodyBytes = 2 << 20 // 2 MiB

// Server serves the Mobius Workbench REST + SSE API and built React frontend.
type Server struct {
	svc       *workbench.Service
	staticDir string
	staticFS  fs.FS
	mux       *http.ServeMux
}

// New constructs an HTTP handler wired to svc. When staticDir is empty, any
// frontend assets embedded via `-tags embed_ui` are served automatically.
func New(svc *workbench.Service, staticDir string) *Server {
	return NewWithFS(svc, staticDir, embeddedStaticFS())
}

// NewWithFS constructs an HTTP handler wired to svc with an explicit fallback fs.FS.
func NewWithFS(svc *workbench.Service, staticDir string, staticFS fs.FS) *Server {
	s := &Server{
		svc:       svc,
		staticDir: strings.TrimSpace(staticDir),
		staticFS:  staticFS,
		mux:       http.NewServeMux(),
	}
	s.routes()
	return s
}

// Handler returns the root http.Handler with localhost-only CORS headers.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if isLocalOrigin(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		s.mux.ServeHTTP(w, r)
	})
}

// ListenAndServe binds strictly to 127.0.0.1 and serves until ctx is cancelled.
func (s *Server) ListenAndServe(ctx context.Context, port int) (string, error) {
	if port <= 0 {
		port = 7777
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "", fmt.Errorf("listen %s: %w", addr, err)
	}
	srv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	url := "http://" + ln.Addr().String()
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	select {
	case err := <-errCh:
		return url, err
	default:
		return url, nil
	}
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/snapshot", s.handleSnapshot)
	s.mux.HandleFunc("GET /api/timeline", s.handleTimeline)
	s.mux.HandleFunc("GET /api/events", s.handleEvents)

	s.mux.HandleFunc("POST /api/messages", s.handleSendMessage)
	s.mux.HandleFunc("POST /api/chats", s.handleNewChat)
	s.mux.HandleFunc("POST /api/chats/{id}/switch", s.handleSwitchChat)
	s.mux.HandleFunc("POST /api/chats/{id}/cancel", s.handleCancelRun)
	s.mux.HandleFunc("DELETE /api/chats/{id}", s.handleDeleteChat)

	s.mux.HandleFunc("POST /api/steer", s.handleSteerTeam)
	s.mux.HandleFunc("POST /api/workdir", s.handleSetWorkDir)
	s.mux.HandleFunc("POST /api/projects", s.handleAddProject)
	s.mux.HandleFunc("DELETE /api/projects", s.handleRemoveProject)
	s.mux.HandleFunc("POST /api/roles/reload", s.handleReloadRoles)
	s.mux.HandleFunc("POST /api/roles", s.handleSaveRole)
	s.mux.HandleFunc("DELETE /api/roles/{id}", s.handleDeleteRole)
	s.mux.HandleFunc("POST /api/teams", s.handleSaveTeam)
	s.mux.HandleFunc("DELETE /api/teams/{id}", s.handleDeleteTeam)
	s.mux.HandleFunc("GET /api/customizations", s.handleGetCustomizations)
	s.mux.HandleFunc("POST /api/rules", s.handleSaveRule)
	s.mux.HandleFunc("DELETE /api/rules/{id}", s.handleDeleteRule)
	s.mux.HandleFunc("POST /api/prompts", s.handleSavePrompt)
	s.mux.HandleFunc("DELETE /api/prompts/{id}", s.handleDeletePrompt)
	s.mux.HandleFunc("POST /api/sensors", s.handleSaveSensor)
	s.mux.HandleFunc("DELETE /api/sensors/{id}", s.handleDeleteSensor)
	s.mux.HandleFunc("POST /api/sensors/detect", s.handleDetectSensors)
	s.mux.HandleFunc("POST /api/guardrails", s.handleSaveGuardrails)

	s.mux.HandleFunc("GET /api/artifacts/content", s.handleReadArtifact)
	s.mux.HandleFunc("GET /api/git/diff", s.handleGitDiff)
	s.mux.HandleFunc("GET /api/git/log", s.handleGitLog)
	s.mux.HandleFunc("GET /api/git/commit", s.handleGitCommit)
	s.mux.HandleFunc("POST /api/git/stage", s.handleGitStage)
	s.mux.HandleFunc("POST /api/git/unstage", s.handleGitUnstage)
	s.mux.HandleFunc("POST /api/git/discard", s.handleGitDiscard)
	s.mux.HandleFunc("GET /api/files", s.handleListFiles)
	s.mux.HandleFunc("GET /api/files/content", s.handleReadFile)
	s.mux.HandleFunc("POST /api/files/write", s.handleWriteFile)
	s.mux.HandleFunc("GET /api/files/search", s.handleSearchFiles)
	s.mux.HandleFunc("POST /api/fs/mkdir", s.handleCreateDir)
	s.mux.HandleFunc("POST /api/fs/rename", s.handleRenamePath)
	s.mux.HandleFunc("DELETE /api/fs/path", s.handleDeletePath)
	s.mux.HandleFunc("GET /api/fs/dir", s.handleListDir)
	s.mux.HandleFunc("POST /api/terminal/run", s.handleRunCommand)

	s.mux.HandleFunc("GET /api/terminals", s.handleListTerminals)
	s.mux.HandleFunc("POST /api/terminals", s.handleCreateTerminal)
	s.mux.HandleFunc("GET /api/terminals/{id}/buffer", s.handleTerminalBuffer)
	s.mux.HandleFunc("POST /api/terminals/{id}/write", s.handleWriteTerminal)
	s.mux.HandleFunc("POST /api/terminals/{id}/resize", s.handleResizeTerminal)
	s.mux.HandleFunc("DELETE /api/terminals/{id}", s.handleCloseTerminal)

	s.mux.HandleFunc("GET /api/automations", s.handleListAutomations)
	s.mux.HandleFunc("POST /api/automations", s.handleSaveAutomation)
	s.mux.HandleFunc("DELETE /api/automations/{id}", s.handleDeleteAutomation)
	s.mux.HandleFunc("POST /api/automations/{id}/run", s.handleRunAutomation)

	s.mux.HandleFunc("GET /api/providers", s.handleListProviders)
	s.mux.HandleFunc("POST /api/models/use", s.handleUseModel)
	s.mux.HandleFunc("POST /api/models/add", s.handleAddModel)
	s.mux.HandleFunc("GET /api/apis", s.handleListAPIs)
	s.mux.HandleFunc("POST /api/apis/use", s.handleUseAPI)
	s.mux.HandleFunc("POST /api/connections", s.handleSaveConnection)

	s.mux.HandleFunc("/", s.handleStatic)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSaveRole(w http.ResponseWriter, r *http.Request) {
	var in workbench.RoleInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.svc.SaveRole(r.Context(), in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteRole(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteRole(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSaveTeam(w http.ResponseWriter, r *http.Request) {
	var in workbench.TeamInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.svc.SaveTeam(r.Context(), in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteTeam(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteTeam(r.Context(), r.PathValue("id")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGetCustomizations(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.GetCustomizations())
}

func (s *Server) handleSaveRule(w http.ResponseWriter, r *http.Request) {
	var in workbench.RuleInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rule, err := s.svc.SaveRule(in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func (s *Server) handleDeleteRule(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteRule(r.PathValue("id")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSavePrompt(w http.ResponseWriter, r *http.Request) {
	var in workbench.PromptInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	prompt, err := s.svc.SavePrompt(in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, prompt)
}

func (s *Server) handleDeletePrompt(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeletePrompt(r.PathValue("id")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSaveSensor(w http.ResponseWriter, r *http.Request) {
	var in workbench.SensorInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	item, err := s.svc.SaveSensor(in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeleteSensor(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteSensor(r.PathValue("id")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDetectSensors(w http.ResponseWriter, _ *http.Request) {
	list, err := s.svc.DetectWorkspaceSensors()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleSaveGuardrails(w http.ResponseWriter, r *http.Request) {
	var body struct {
		MaxSteps       int `json:"max_steps"`
		TimeoutSeconds int `json:"timeout_seconds"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	limits, err := s.svc.SaveGuardrails(body.MaxSteps, body.TimeoutSeconds)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, limits)
}

func (s *Server) handleSnapshot(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.Snapshot())
}

func (s *Server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	chatID := r.URL.Query().Get("chat_id")
	roleID := r.URL.Query().Get("role_id")
	writeJSON(w, http.StatusOK, s.svc.Timeline(chatID, roleID))
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch, unsub := s.svc.Subscribe()
	defer unsub()

	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	keepalive := time.NewTicker(20 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			payload, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: workbench\ndata: %s\n\n", payload)
			flusher.Flush()
		}
	}
}

func (s *Server) handleSendMessage(w http.ResponseWriter, r *http.Request) {
	var req workbench.SendMessageRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.svc.SendMessage(r.Context(), req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func (s *Server) handleNewChat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		WorkDir string `json:"work_dir"`
	}
	if r.Body != nil {
		_ = decodeJSON(w, r, &body)
	}
	var (
		c   workbench.ChatItem
		err error
	)
	if strings.TrimSpace(body.WorkDir) != "" {
		c, err = s.svc.NewChatInProject(r.Context(), body.WorkDir)
	} else {
		c, err = s.svc.NewChat(r.Context())
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) handleSwitchChat(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.SwitchChat(r.PathValue("id")); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleCancelRun(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.CancelRun(r.PathValue("id")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": true})
}

func (s *Server) handleDeleteChat(w http.ResponseWriter, r *http.Request) {
	next, err := s.svc.DeleteChat(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, next)
}

func (s *Server) handleSteerTeam(w http.ResponseWriter, r *http.Request) {
	var req workbench.SteerTeamRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.svc.SteerTeam(r.Context(), req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSetWorkDir(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	resolved, err := s.svc.SetWorkDir(body.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"work_dir": resolved})
}

func (s *Server) handleReloadRoles(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ChatID string `json:"chat_id"`
	}
	_ = decodeJSON(w, r, &body)
	if err := s.svc.ReloadRoles(r.Context(), body.ChatID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleReadArtifact(w http.ResponseWriter, r *http.Request) {
	ref := r.URL.Query().Get("ref")
	content, err := s.svc.ReadArtifact(ref)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"ref": ref, "content": content})
}

func (s *Server) handleGitDiff(w http.ResponseWriter, r *http.Request) {
	file := r.URL.Query().Get("file")
	diff, err := s.svc.GitDiff(file)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"file": file, "diff": diff})
}

func (s *Server) handleGitLog(w http.ResponseWriter, r *http.Request) {
	limit := 150
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = parsed
		}
	}
	commits, err := s.svc.GitLog(limit)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, commits)
}

func (s *Server) handleGitCommit(w http.ResponseWriter, r *http.Request) {
	hash := r.URL.Query().Get("hash")
	file := r.URL.Query().Get("file")
	detail, err := s.svc.GitCommitDetail(hash, file)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleListFiles(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	writeJSON(w, http.StatusOK, s.svc.ListFiles(q))
}

func (s *Server) handleReadFile(w http.ResponseWriter, r *http.Request) {
	file := r.URL.Query().Get("file")
	content, err := s.svc.ReadFile(file)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"file": file, "content": content})
}

func (s *Server) handleListDir(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	entries, err := s.svc.ListDir(p)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) handleWriteFile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.svc.WriteFile(body.Path, body.Content); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSearchFiles(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	caseSensitive := r.URL.Query().Get("case") == "1" || r.URL.Query().Get("case") == "true"
	useRegex := r.URL.Query().Get("regex") == "1" || r.URL.Query().Get("regex") == "true"
	limit := 150
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	matches, err := s.svc.SearchFiles(q, caseSensitive, useRegex, limit)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, matches)
}

func (s *Server) handleCreateDir(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.svc.CreateDir(body.Path); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRenamePath(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OldPath string `json:"old_path"`
		NewPath string `json:"new_path"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.svc.RenamePath(body.OldPath, body.NewPath); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeletePath(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.svc.DeletePath(body.Path); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGitStage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		File string `json:"file"`
	}
	if r.Body != nil {
		_ = decodeJSON(w, r, &body)
	}
	if err := s.svc.GitStage(body.File); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGitUnstage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		File string `json:"file"`
	}
	if r.Body != nil {
		_ = decodeJSON(w, r, &body)
	}
	if err := s.svc.GitUnstage(body.File); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGitDiscard(w http.ResponseWriter, r *http.Request) {
	var body struct {
		File string `json:"file"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.svc.GitDiscard(body.File); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListTerminals(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.ListTerminals())
}

func (s *Server) handleCreateTerminal(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Cols int `json:"cols"`
		Rows int `json:"rows"`
	}
	if r.Body != nil {
		_ = decodeJSON(w, r, &body)
	}
	sess, err := s.svc.CreateTerminal(body.Cols, body.Rows)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, sess)
}

func (s *Server) handleTerminalBuffer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "data": s.svc.TerminalBuffer(id)})
}

func (s *Server) handleWriteTerminal(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Data string `json:"data"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.svc.WriteTerminal(r.PathValue("id"), body.Data); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleResizeTerminal(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Cols int `json:"cols"`
		Rows int `json:"rows"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.svc.ResizeTerminal(r.PathValue("id"), body.Cols, body.Rows); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleCloseTerminal(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.CloseTerminal(r.PathValue("id")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRunCommand(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Command string `json:"command"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.svc.RunCommand(r.Context(), body.Command)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAddProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	pf, err := s.svc.AddProject(body.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pf)
}

func (s *Server) handleRemoveProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.svc.RemoveProject(body.Path); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListAutomations(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.ListAutomations())
}

func (s *Server) handleSaveAutomation(w http.ResponseWriter, r *http.Request) {
	var in workbench.AutomationInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.svc.SaveAutomation(in)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteAutomation(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteAutomation(r.PathValue("id")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRunAutomation(w http.ResponseWriter, r *http.Request) {
	chatID, err := s.svc.RunAutomation(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"chat_id": chatID})
}

func (s *Server) handleListProviders(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.ListProviders())
}

func (s *Server) handleUseModel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ProviderID string `json:"provider_id"`
		Model      string `json:"model"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.svc.UseModel(body.ProviderID, body.Model); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAddModel(w http.ResponseWriter, r *http.Request) {
	var in workbench.AddModelInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.svc.AddProviderModel(in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListAPIs(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.svc.ListAPIs())
}

func (s *Server) handleUseAPI(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.svc.UseAPI(body.ID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleSaveConnection(w http.ResponseWriter, r *http.Request) {
	var in workbench.ConnectionInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.svc.SaveConnection(in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if s.staticDir == "" {
		if s.staticFS != nil {
			s.serveStaticFS(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "Mobius Workbench API is running. Build the frontend with `make ui-build` or `make build-with-ui`.\n")
		return
	}
	clean := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
	if clean == "." || clean == "" {
		clean = "index.html"
	}
	baseAbs, err := filepath.Abs(s.staticDir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	target := filepath.Join(baseAbs, clean)
	rel, err := filepath.Rel(baseAbs, target)
	if err != nil || strings.HasPrefix(rel, "..") {
		http.NotFound(w, r)
		return
	}
	if info, err := os.Stat(target); err == nil && !info.IsDir() {
		http.ServeFile(w, r, target)
		return
	}
	indexPath := filepath.Join(baseAbs, "index.html")
	if _, err := os.Stat(indexPath); err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "Mobius Workbench API is running. Run `make ui-build` to compile desktop/frontend/dist.\n")
		return
	}
	http.ServeFile(w, r, indexPath)
}

func (s *Server) serveStaticFS(w http.ResponseWriter, r *http.Request) {
	clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if clean == "" || clean == "." {
		clean = "index.html"
	}
	if !fs.ValidPath(clean) {
		http.NotFound(w, r)
		return
	}
	if info, err := fs.Stat(s.staticFS, clean); err == nil && !info.IsDir() {
		http.ServeFileFS(w, r, s.staticFS, clean)
		return
	}
	if _, err := fs.Stat(s.staticFS, "index.html"); err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeFileFS(w, r, s.staticFS, "index.html")
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func isLocalOrigin(origin string) bool {
	if origin == "" {
		return false
	}
	return strings.HasPrefix(origin, "http://localhost:") ||
		strings.HasPrefix(origin, "http://127.0.0.1:") ||
		origin == "http://localhost" ||
		origin == "http://127.0.0.1" ||
		strings.HasPrefix(origin, "wails://")
}
