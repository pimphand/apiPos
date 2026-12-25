package role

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

func TestCreateRoleRejectsBlankNameBeforePersistence(t *testing.T) {
	ctx := auth.ContextWithClaims(context.Background(), &auth.Claims{RoleName: "superadmin"})
	_, err := NewService(&repository.Repositories{}).CreateRole(ctx, " \t", "")
	require.Error(t, err)
	require.Equal(t, codes.InvalidArgument, apperror.MapError(err).Code)
}

func TestUpdateRoleRejectsBlankNameBeforeDatabaseAccess(t *testing.T) {
	ctx := auth.ContextWithClaims(context.Background(), &auth.Claims{RoleName: "superadmin"})
	_, err := NewService(&repository.Repositories{}).UpdateRole(ctx, uuid.NewString(), " ", "")
	require.Error(t, err)
	require.Equal(t, codes.InvalidArgument, apperror.MapError(err).Code)
}
