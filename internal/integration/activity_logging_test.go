package integration

import (
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"apiPos/internal/activitylog"
	"apiPos/internal/auth"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/handler"
	"apiPos/internal/repository"
)

func TestActivityLoggerRecordsActorAndListsNewestFirst(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping database-backed activity log test")
	}
	db := newTestDB(t, dsn)
	role := gormdb.Role{ID: uuid.New(), Name: "admin"}
	require.NoError(t, db.Create(&role).Error)
	tenant := seedTenant(t, db, role, "activity-log", 100)
	ctx := auth.ContextWithClaims(t.Context(), &auth.Claims{
		UserID: tenant.user.ID.String(), StoreID: tenant.store.ID.String(), Username: tenant.user.Username, RoleName: "admin",
	})
	logger := handler.NewActivityLogger(activitylog.NewService(repository.New(db)))
	logger.Log(ctx, "CREATE", "products", uuid.NewString(), `{"name":"Coffee"}`)
	logger.LogWithUser(ctx, tenant.user.ID.String(), tenant.store.ID.String(), tenant.user.Username, "LOGIN", "auth", tenant.user.ID.String(), `{}`)

	logs, total, err := activitylog.NewService(repository.New(db)).ListLogs(ctx, "", "", "", "", "", 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, logs, 2)
	require.Equal(t, "LOGIN", logs[0].Action)
	require.Equal(t, tenant.user.ID, logs[0].UserID)
	require.Equal(t, tenant.store.ID, logs[0].StoreID)
}
