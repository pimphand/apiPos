package table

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

func TestCreateTableRejectsBlankCodeBeforePersistence(t *testing.T) {
	ctx := auth.ContextWithClaims(context.Background(), &auth.Claims{StoreID: uuid.NewString(), RoleName: "admin"})
	_, err := NewService(&repository.Repositories{}).CreateTable(ctx, " \t", "Table")
	require.Error(t, err)
	require.Equal(t, codes.InvalidArgument, apperror.MapError(err).Code)
}
