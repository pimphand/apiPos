package handler

import (
	"context"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"

	"apiPos/internal/apperror"
	"apiPos/internal/auth"
	"apiPos/internal/objectstore"
	"apiPos/internal/product"
	"apiPos/internal/repository"
)

const maxProductPhotoBytes = 10 << 20

// ProductPhotoHandler handles tenant-scoped product photo uploads.
type ProductPhotoHandler struct {
	service *product.Service
	repos   *repository.Repositories
	auth    *auth.AuthService
	logs    *ActivityLogger
	store   *objectstore.R2
}

// NewProductPhotoHandler creates a product photo handler.
func NewProductPhotoHandler(service *product.Service, repos *repository.Repositories, authService *auth.AuthService, logs *ActivityLogger, store *objectstore.R2) *ProductPhotoHandler {
	return &ProductPhotoHandler{service: service, repos: repos, auth: authService, logs: logs, store: store}
}

func (h *ProductPhotoHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	claims, err := h.auth.ClaimsFromRequest(r)
	if err != nil {
		writeProductPhotoError(w, apperror.ErrUnauthorized)
		return
	}
	ctx := auth.ContextWithClaims(r.Context(), claims)
	if claims.RoleName != "superadmin" {
		permissions, err := h.repos.RolePermission.GetByRoleID(ctx, claims.RoleID)
		if err != nil {
			writeProductPhotoError(w, apperror.Wrap(apperror.ErrInternal, "Unable to check product permissions", err))
			return
		}
		allowed := false
		for _, permission := range permissions {
			if permission.Name == "products.update" {
				allowed = true
				break
			}
		}
		if !allowed {
			writeProductPhotoError(w, apperror.ErrForbidden)
			return
		}
	}
	item, err := h.service.GetProduct(ctx, r.PathValue("id"))
	if err != nil {
		writeProductPhotoError(w, err)
		return
	}
	if h.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "product photo storage is not configured"})
		return
	}
	keyPrefix := "stores/" + item.StoreID.String() + "/products/" + item.ID.String() + "/photo/"
	key := keyPrefix + uuid.NewString()
	imageURL, ok := h.store.PublicURL(key)
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "R2_PUBLIC_URL is required for product photos"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxProductPhotoBytes+(1<<20))
	if err := r.ParseMultipartForm(maxProductPhotoBytes); err != nil {
		writeProductPhotoError(w, apperror.Wrap(apperror.ErrInvalidRequest, "Product photo must be under 10 MB", nil))
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeProductPhotoError(w, apperror.Wrap(apperror.ErrInvalidRequest, "Product photo file is required", nil))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxProductPhotoBytes+1))
	if err != nil || len(data) == 0 || len(data) > maxProductPhotoBytes {
		writeProductPhotoError(w, apperror.Wrap(apperror.ErrInvalidRequest, "Product photo must be under 10 MB", nil))
		return
	}
	contentType := http.DetectContentType(data)
	switch contentType {
	case "image/jpeg", "image/png", "image/webp":
	default:
		writeProductPhotoError(w, apperror.Wrap(apperror.ErrInvalidRequest, "Only JPEG, PNG, and WebP photos are accepted", nil))
		return
	}
	if err := h.store.PutWithContentType(ctx, key, data, contentType); err != nil {
		log.Printf("failed to upload product photo for %s", item.ID)
		writeProductPhotoError(w, apperror.Wrap(apperror.ErrInternal, "Unable to store product photo", err))
		return
	}
	if err := h.service.UpdateImageURL(ctx, item.ID.String(), imageURL); err != nil {
		if cleanupErr := h.store.Delete(context.WithoutCancel(ctx), key); cleanupErr != nil {
			log.Printf("failed to clean up product photo for %s", item.ID)
		}
		writeProductPhotoError(w, err)
		return
	}
	oldURLPrefix, _ := h.store.PublicURL(keyPrefix)
	if strings.HasPrefix(item.ImageURL, oldURLPrefix) {
		oldKey := strings.TrimPrefix(item.ImageURL, oldURLPrefix)
		if oldKey != "" {
			if cleanupErr := h.store.Delete(context.WithoutCancel(ctx), oldKey); cleanupErr != nil {
				log.Printf("failed to remove replaced product photo for %s", item.ID)
			}
		}
	}
	if h.logs != nil {
		h.logs.Log(ctx, "UPDATE", "products", item.ID.String(), `{"image_url_updated":true}`)
	}
	writeJSON(w, http.StatusCreated, map[string]string{"image_url": imageURL})
}

func writeProductPhotoError(w http.ResponseWriter, err error) {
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
	writeJSON(w, status, map[string]string{"code": appErr.Code.String(), "message": appErr.Message})
}
