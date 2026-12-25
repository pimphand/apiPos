package permission

import (
	"context"
	"testing"

	"apiPos/internal/apperror"
	"apiPos/internal/auth"
	"apiPos/internal/repository"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
)

func TestCreatePermissionRejectsMissingFieldsBeforePersistence(t *testing.T) {
	ctx := auth.ContextWithClaims(context.Background(), &auth.Claims{RoleName: "superadmin"})
	_, err := NewService(&repository.Repositories{}).CreatePermission(ctx, "", "users", "read", "")
	require.Error(t, err)
	require.Equal(t, codes.InvalidArgument, apperror.MapError(err).Code)
}

func TestUpdatePermissionRejectsMissingFieldsBeforeDatabaseAccess(t *testing.T) {
	ctx := auth.ContextWithClaims(context.Background(), &auth.Claims{RoleName: "superadmin"})
	_, err := NewService(&repository.Repositories{}).UpdatePermission(ctx, uuid.NewString(), "", "users", "read", "")
	require.Error(t, err)
	require.Equal(t, codes.InvalidArgument, apperror.MapError(err).Code)
}
