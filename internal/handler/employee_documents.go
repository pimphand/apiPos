package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"

	"apiPos/internal/activitylog"
	"apiPos/internal/apperror"
	"apiPos/internal/auth"
	"apiPos/internal/objectstore"
	"apiPos/internal/repository"
	"apiPos/internal/staff"
)

const maxEmployeeDocumentSize = 10 << 20

type EmployeeDocumentHandler struct {
	service *staff.Service
	auth    *auth.AuthService
	logs    *ActivityLogger
	store   *objectstore.R2
	repos   *repository.Repositories
}

func NewEmployeeDocumentHandler(service *staff.Service, authService *auth.AuthService, activity *activitylog.Service, repos *repository.Repositories, store *objectstore.R2) *EmployeeDocumentHandler {
	return &EmployeeDocumentHandler{service: service, auth: authService, logs: NewActivityLogger(activity), repos: repos, store: store}
}

func (h *EmployeeDocumentHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	claims, err := h.auth.ClaimsFromRequest(r)
	if err != nil {
		h.writeError(w, apperror.ErrUnauthorized)
		return
	}
	storeID, err := scopeStore(auth.ContextWithClaims(r.Context(), claims), "")
	if err != nil {
		h.writeError(w, err)
		return
	}
	ctx := auth.ContextWithClaims(r.Context(), claims)
	employeeID := r.PathValue("employeeID")
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/documents/upload"):
		if !h.can(ctx, claims.RoleName, claims.RoleID, "employees.update") {
			h.writeError(w, apperror.ErrForbidden)
			return
		}
		h.upload(w, r, ctx, storeID, employeeID, claims.UserID)
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/download"):
		if !h.can(ctx, claims.RoleName, claims.RoleID, "employees.read") {
			h.writeError(w, apperror.ErrForbidden)
			return
		}
		documentID := r.PathValue("documentID")
		doc, getErr := h.service.GetEmployeeDocument(ctx, storeID, employeeID, documentID)
		if getErr != nil {
			h.writeError(w, getErr)
			return
		}
		url, urlErr := h.store.PrivateURL(ctx, doc.ObjectKey, doc.ContentType)
		if urlErr != nil {
			h.writeError(w, apperror.ErrInternal)
			return
		}
		h.logs.Log(ctx, "VIEW", "employee_documents", doc.ID.String(), `{}`)
		http.Redirect(w, r, url, http.StatusFound)
	default:
		http.NotFound(w, r)
	}
}

func (h *EmployeeDocumentHandler) can(ctx context.Context, roleName, roleID, permission string) bool {
	if roleName == "superadmin" {
		return true
	}
	var count int64
	return h.repos.DB().WithContext(ctx).Table("permissions").Joins("JOIN role_permissions ON role_permissions.permission_id = permissions.id").Where("role_permissions.role_id = ? AND permissions.name = ?", roleID, permission).Count(&count).Error == nil && count > 0
}

func (h *EmployeeDocumentHandler) upload(w http.ResponseWriter, r *http.Request, ctx context.Context, storeID, employeeID, userID string) {
	r.Body = http.MaxBytesReader(w, r.Body, maxEmployeeDocumentSize+1<<20)
	if err := r.ParseMultipartForm(maxEmployeeDocumentSize); err != nil {
		h.writeError(w, apperror.Wrap(apperror.ErrInvalidRequest, "Document exceeds the 10 MB limit or has an invalid form", nil))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		h.writeError(w, apperror.Wrap(apperror.ErrInvalidRequest, "A document file is required", nil))
		return
	}
	defer file.Close()
	name := sanitizeDocumentName(header.Filename)
	if name == "" || len(name) > 255 {
		h.writeError(w, apperror.Wrap(apperror.ErrInvalidRequest, "Document filename must be between 1 and 255 characters", nil))
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, maxEmployeeDocumentSize+1))
	if err != nil || len(data) == 0 || len(data) > maxEmployeeDocumentSize {
		h.writeError(w, apperror.Wrap(apperror.ErrInvalidRequest, "Document must be between 1 byte and 10 MB", nil))
		return
	}
	contentType := http.DetectContentType(data)
	switch contentType {
	case "application/pdf", "image/jpeg", "image/png":
	default:
		h.writeError(w, apperror.Wrap(apperror.ErrInvalidRequest, "Only PDF, JPEG, and PNG documents are accepted", nil))
		return
	}
	expiresAt := ""
	if raw := strings.TrimSpace(r.FormValue("expires_at")); raw != "" {
		if _, err := time.Parse("2006-01-02", raw); err != nil {
			h.writeError(w, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid expires_at", nil))
			return
		}
		expiresAt = raw
	}
	var expiry *time.Time
	if expiresAt != "" {
		parsed, _ := time.Parse("2006-01-02", expiresAt)
		expiry = &parsed
	}
	if _, err := uuid.Parse(employeeID); err != nil {
		h.writeError(w, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid employee_id", nil))
		return
	}
	key := "employees/" + storeID + "/" + employeeID + "/" + uuid.NewString() + "-" + name
	if err = h.store.PutWithContentType(ctx, key, data, contentType); err != nil {
		h.writeError(w, apperror.Wrap(apperror.ErrInternal, "Failed to store employee document", err))
		return
	}
	doc, err := h.service.CreateDocument(ctx, storeID, employeeID, userID, r.FormValue("document_type"), name, key, contentType, int64(len(data)), expiry)
	if err != nil {
		_ = h.store.Delete(ctx, key)
		h.writeError(w, err)
		return
	}
	h.logs.Log(ctx, "CREATE", "employee_documents", doc.ID.String(), `{"document_type":"`+doc.DocumentType+`"}`)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"document": map[string]any{"id": doc.ID.String(), "employee_id": doc.EmployeeID.String(), "document_type": doc.DocumentType, "file_name": doc.FileName, "content_type": doc.ContentType, "size_bytes": doc.SizeBytes, "expires_at": formatDate(doc.ExpiresAt), "download_url": "/api/v1/employees/" + employeeID + "/documents/" + doc.ID.String() + "/download"}})
}

func (h *EmployeeDocumentHandler) writeError(w http.ResponseWriter, err error) {
	appErr := apperror.MapError(err)
	status := http.StatusInternalServerError
	switch appErr.Code {
	case codes.InvalidArgument:
		status = http.StatusBadRequest
	case codes.Unauthenticated:
		status = http.StatusUnauthorized
	case codes.PermissionDenied:
		status = http.StatusForbidden
	case codes.NotFound:
		status = http.StatusNotFound
	case codes.AlreadyExists:
		status = http.StatusConflict
	case codes.FailedPrecondition:
		status = http.StatusConflict
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": appErr.Code.String(), "message": appErr.Message})
}

func sanitizeDocumentName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.ReplaceAll(name, "..", "")
	return strings.TrimSpace(name)
}
