package handler

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"apiPos/internal/auth"
)

// shortcut: caps each response at 4 MiB; raise it if normal 30-minute logs exceed it.
const maxContainerLogBytes = 4 << 20

type ContainerLogsHandler struct {
	authService    *auth.AuthService
	activityLogger *ActivityLogger
	client         *http.Client
}

func NewContainerLogsHandler(authService *auth.AuthService, activityLogger *ActivityLogger) *ContainerLogsHandler {
	return &ContainerLogsHandler{
		authService:    authService,
		activityLogger: activityLogger,
		client:         &http.Client{Timeout: 15 * time.Second},
	}
}

func (h *ContainerLogsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims, err := h.authService.ClaimsFromRequest(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
		return
	}
	if claims.RoleName != "superadmin" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "superadmin role required"})
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}

	query := url.Values{
		"stdout":     {"1"},
		"stderr":     {"1"},
		"timestamps": {"1"},
		"since":      {strconv.FormatInt(time.Now().Add(-30*time.Minute).Unix(), 10)},
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "http://docker-socket-proxy:2375/containers/pos-app/logs?"+query.Encode(), nil)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unable to retrieve application logs"})
		return
	}
	resp, err := h.client.Do(req)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "application log service is unavailable"})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "unable to retrieve application logs"})
		return
	}
	logs, truncated, err := readDockerLogStream(resp.Body, maxContainerLogBytes)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "unable to read application logs"})
		return
	}

	if h.activityLogger != nil {
		h.activityLogger.Log(auth.ContextWithClaims(r.Context(), claims), "VIEW", "container_logs", "pos-app", `{"since":"30m"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"container": "pos-app", "since": "30m", "logs": string(logs), "truncated": truncated})
}

func readDockerLogStream(src io.Reader, limit int) ([]byte, bool, error) {
	var logs []byte
	var header [8]byte
	for {
		_, err := io.ReadFull(src, header[:])
		if err == io.EOF {
			return logs, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		if (header[0] != 1 && header[0] != 2) || header[1] != 0 || header[2] != 0 || header[3] != 0 {
			return nil, false, fmt.Errorf("invalid Docker log frame")
		}
		frameSize := int(binary.BigEndian.Uint32(header[4:]))
		remaining := limit - len(logs)
		if frameSize > remaining {
			if remaining > 0 {
				part := make([]byte, remaining)
				if _, err := io.ReadFull(src, part); err != nil {
					return nil, false, err
				}
				logs = append(logs, part...)
			}
			return logs, true, nil
		}
		start := len(logs)
		logs = append(logs, make([]byte, frameSize)...)
		if _, err := io.ReadFull(src, logs[start:]); err != nil {
			return nil, false, err
		}
	}
}
