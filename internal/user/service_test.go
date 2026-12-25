package user

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"apiPos/internal/apperror"
	"apiPos/internal/auth"
	"apiPos/internal/repository"
	"google.golang.org/grpc/codes"
)

// ListUsers must never fall back to "all stores": without claims there is no
// tenant to scope to, so the call is rejected before any query runs.
func TestListUsersRequiresTenantScope(t *testing.T) {
	svc := NewService(&repository.Repositories{}, nil)

	t.Run("no claims", func(t *testing.T) {
		users, total, err := svc.ListUsers(context.Background(), "", "", 1, 20)
		require.Error(t, err)
		assert.ErrorIs(t, err, apperror.ErrUnauthorized)
		assert.Nil(t, users)
		assert.Zero(t, total)
	})

	t.Run("non-superadmin without store", func(t *testing.T) {
		ctx := auth.ContextWithClaims(context.Background(), &auth.Claims{
			UserID:   "11111111-1111-1111-1111-111111111111",
			RoleName: "admin",
		})
		_, _, err := svc.ListUsers(ctx, "", "", 1, 20)
		require.Error(t, err)
		assert.ErrorIs(t, err, apperror.ErrUnauthorized)
	})
}

func TestCreateUserRejectsEmptyFieldsInvalidEmailAndWeakPassword(t *testing.T) {
	svc := NewService(&repository.Repositories{}, nil)
	requests := []struct {
		username, email, password, fullName string
	}{
		{},
		{username: "cashier", email: "not-email", password: "Cashier123", fullName: "Cashier"},
		{username: "cashier", email: "cashier@example.com", password: "", fullName: "Cashier"},
		{username: "cashier", email: "cashier@example.com", password: "password", fullName: "Cashier"},
		{username: "cashier", email: "cashier@example.com", password: "Cashier123", fullName: " "},
	}
	for _, request := range requests {
		_, err := svc.CreateUser(context.Background(), request.username, request.email, request.password, request.fullName, "", "")
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, apperror.MapError(err).Code)
	}
	_, err := svc.CreateUser(context.Background(), "cashier", "cashier@example.com", "Cashier123", "Cashier", "", "")
	require.Error(t, err)
	assert.Equal(t, codes.InvalidArgument, apperror.MapError(err).Code)
	_, _, err = svc.Register(context.Background(), "owner", "not-email", "Cashier123", "Owner", "", "Store")
	require.Error(t, err)
	assert.Equal(t, codes.InvalidArgument, apperror.MapError(err).Code)
}

func TestUpdateUserRejectsMissingOrInvalidEmailBeforeDatabaseAccess(t *testing.T) {
	svc := NewService(&repository.Repositories{}, nil)
	for _, email := range []string{"", "not-email"} {
		_, err := svc.UpdateUser(context.Background(), uuid.NewString(), email, "Cashier", "", "", true)
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, apperror.MapError(err).Code)
	}
	for _, request := range []struct{ email, name string }{
		{email: "", name: "Cashier"},
		{email: "cashier@example.com", name: " "},
	} {
		_, err := svc.UpdateUser(context.Background(), uuid.NewString(), request.email, request.name, "", "", true)
		require.Error(t, err)
		assert.Equal(t, codes.InvalidArgument, apperror.MapError(err).Code)
	}
}
