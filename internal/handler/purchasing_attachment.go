package handler

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"apiPos/internal/auth"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/objectstore"
	"apiPos/internal/purchasing"
	"apiPos/internal/repository"
)

const maxPurchasingPhotoBytes = 10 << 20

type PurchasingAttachmentHandler struct {
	service        *purchasing.Service
	repositories   *repository.Repositories
	authService    *auth.AuthService
	activityLogger *ActivityLogger
	store          *objectstore.R2
}

func NewPurchasingAttachmentHandler(service *purchasing.Service, repositories *repository.Repositories, authService *auth.AuthService, activityLogger *ActivityLogger, store *objectstore.R2) *PurchasingAttachmentHandler {
	return &PurchasingAttachmentHandler{service: service, repositories: repositories, authService: authService, activityLogger: activityLogger, store: store}
}

type purchasingAttachmentResponse struct {
	ID          string    `json:"id"`
	OwnerType   string    `json:"owner_type"`
	OwnerID     string    `json:"owner_id"`
	FileName    string    `json:"file_name"`
	ContentType string    `json:"content_type"`
	SizeBytes   int64     `json:"size_bytes"`
	URL         string    `json:"url"`
	CreatedAt   time.Time `json:"created_at"`
}

func (h *PurchasingAttachmentHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims, err := h.authService.ClaimsFromRequest(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
		return
	}
	storeID, err := uuid.Parse(claims.StoreID)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "store context required"})
		return
	}
	userID, err := uuid.Parse(claims.UserID)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
		return
	}
	r = r.WithContext(auth.ContextWithClaims(r.Context(), claims))
	if h.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "purchasing photo storage is not configured"})
		return
	}

	switch r.Method {
	case http.MethodGet:
		h.list(w, r, claims, storeID)
	case http.MethodPost:
		h.upload(w, r, claims, storeID, userID)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func (h *PurchasingAttachmentHandler) list(w http.ResponseWriter, r *http.Request, claims *auth.Claims, storeID uuid.UUID) {
	if !h.requirePermission(w, r, claims, "purchasing.read") {
		return
	}
	ownerType, ownerID, ok := attachmentOwnerFromQuery(w, r)
	if !ok {
		return
	}
	rows, err := h.service.ListAttachments(r.Context(), storeID, ownerType, ownerID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unable to load evidence photos"})
		return
	}
	attachments := make([]purchasingAttachmentResponse, 0, len(rows))
	for _, row := range rows {
		url, err := h.store.URL(r.Context(), row.ObjectKey)
		if err != nil {
			log.Printf("failed to sign purchasing attachment %s", row.ID)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unable to open evidence photos"})
			return
		}
		attachments = append(attachments, attachmentResponse(row, url))
	}
	writeJSON(w, http.StatusOK, map[string]any{"attachments": attachments, "total_count": len(attachments)})
}

func (h *PurchasingAttachmentHandler) upload(w http.ResponseWriter, r *http.Request, claims *auth.Claims, storeID, userID uuid.UUID) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPurchasingPhotoBytes+(1<<20))
	if err := r.ParseMultipartForm(maxPurchasingPhotoBytes); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "photo must be a valid image under 10 MB"})
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	ownerType := strings.ToUpper(strings.TrimSpace(r.FormValue("owner_type")))
	ownerID, err := uuid.Parse(strings.TrimSpace(r.FormValue("owner_id")))
	if err != nil || (ownerType != purchasing.AttachmentGoodsReceipt && ownerType != purchasing.AttachmentSupplierInvoice) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid owner_type and owner_id are required"})
		return
	}
	permission := "purchasing.receive"
	if ownerType == purchasing.AttachmentSupplierInvoice {
		permission = "purchasing.invoice"
	}
	if !h.requirePermission(w, r, claims, permission) {
		return
	}
	if err := h.service.ValidateAttachmentOwner(r.Context(), storeID, ownerType, ownerID); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "evidence can only be attached to an active document in your store"})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "photo file is required"})
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxPurchasingPhotoBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxPurchasingPhotoBytes || !isWebP(data) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "photo must be converted to WebP and under 10 MB"})
		return
	}

	id := uuid.New()
	key := fmt.Sprintf("stores/%s/purchasing/%s/%s/%s.webp", storeID, strings.ToLower(ownerType), ownerID, id)
	if err := h.store.Put(r.Context(), key, data); err != nil {
		log.Printf("failed to upload purchasing photo %s", id)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "unable to store evidence photo"})
		return
	}
	url, err := h.store.URL(r.Context(), key)
	if err != nil {
		if cleanupErr := h.store.Delete(context.WithoutCancel(r.Context()), key); cleanupErr != nil {
			log.Printf("failed to clean up purchasing attachment %s", id)
		}
		log.Printf("failed to create URL for purchasing attachment %s", id)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unable to open evidence photo"})
		return
	}
	row := &gormdb.PurchasingAttachment{
		ID: id, StoreID: storeID, OwnerType: ownerType, OwnerID: ownerID, ObjectKey: key,
		FileName: webpFileName(header.Filename), ContentType: "image/webp", SizeBytes: int64(len(data)), CreatedBy: userID,
	}
	if err := h.service.CreateAttachment(r.Context(), row); err != nil {
		if cleanupErr := h.store.Delete(context.WithoutCancel(r.Context()), key); cleanupErr != nil {
			log.Printf("failed to clean up purchasing attachment %s", id)
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unable to attach evidence photo to document"})
		return
	}
	if h.activityLogger != nil {
		h.activityLogger.Log(r.Context(), "CREATE", "purchasing_attachments", id.String(), fmt.Sprintf(`{"owner_type":%q,"owner_id":%q,"size_bytes":%d}`, ownerType, ownerID, len(data)))
	}
	writeJSON(w, http.StatusCreated, map[string]any{"attachment": attachmentResponse(*row, url)})
}

func (h *PurchasingAttachmentHandler) requirePermission(w http.ResponseWriter, r *http.Request, claims *auth.Claims, required string) bool {
	if claims.RoleName == "superadmin" {
		return true
	}
	permissions, err := h.repositories.RolePermission.GetByRoleID(r.Context(), claims.RoleID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "unable to check permissions"})
		return false
	}
	for _, permission := range permissions {
		if permission.Name == required {
			return true
		}
	}
	writeJSON(w, http.StatusForbidden, map[string]string{"error": "insufficient permissions"})
	return false
}

func attachmentOwnerFromQuery(w http.ResponseWriter, r *http.Request) (string, uuid.UUID, bool) {
	ownerType := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("owner_type")))
	ownerID, err := uuid.Parse(r.URL.Query().Get("owner_id"))
	if err != nil || (ownerType != purchasing.AttachmentGoodsReceipt && ownerType != purchasing.AttachmentSupplierInvoice) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid owner_type and owner_id are required"})
		return "", uuid.Nil, false
	}
	return ownerType, ownerID, true
}

func attachmentResponse(row gormdb.PurchasingAttachment, url string) purchasingAttachmentResponse {
	return purchasingAttachmentResponse{ID: row.ID.String(), OwnerType: row.OwnerType, OwnerID: row.OwnerID.String(), FileName: row.FileName, ContentType: row.ContentType, SizeBytes: row.SizeBytes, URL: url, CreatedAt: row.CreatedAt}
}

func webpFileName(name string) string {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	base = strings.Map(func(r rune) rune {
		if r < 32 || r == '/' || r == '\\' {
			return -1
		}
		return r
	}, base)
	base = strings.TrimSpace(base)
	if base == "" || base == "." {
		base = "bukti"
	}
	runes := []rune(base)
	if len(runes) > 250 {
		base = string(runes[:250])
	}
	return base + ".webp"
}

func isWebP(data []byte) bool {
	return len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP"))
}
