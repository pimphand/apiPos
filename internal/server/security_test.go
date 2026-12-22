package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	kdsv1 "apiPos/gen/kds/v1"
	userv1 "apiPos/gen/user/v1"

	"github.com/stretchr/testify/require"
)

func TestToggleUserActiveRequiresUserUpdatePermission(t *testing.T) {
	require.Equal(t, "users.update", endpointPermissions()[userv1.UserService_ToggleUserActive_FullMethodName])
}

func TestKDSMethodsRequirePermissions(t *testing.T) {
	permissions := endpointPermissions()
	require.Equal(t, "kds.read", permissions[kdsv1.KDSService_ListTickets_FullMethodName])
	require.Equal(t, "kds.update", permissions[kdsv1.KDSService_UpdateTicketStatus_FullMethodName])
	require.Equal(t, "kds.update", permissions[kdsv1.KDSService_SetTicketPriority_FullMethodName])
	require.Equal(t, "kds.update", permissions[kdsv1.KDSService_MarkOrderServed_FullMethodName])
}

func TestKDSCORSAllowsOnlyConfiguredOrSameOrigin(t *testing.T) {
	handler := kdsCORS(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), "https://pos.example.com/app")

	allowed := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodOptions, "http://api.example.com/api/v1/kds/tickets", nil)
	request.Header.Set("Origin", "https://pos.example.com")
	handler.ServeHTTP(allowed, request)
	require.Equal(t, http.StatusNoContent, allowed.Code)
	require.Equal(t, "https://pos.example.com", allowed.Header().Get("Access-Control-Allow-Origin"))

	blocked := httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodOptions, "http://api.example.com/api/v1/kds/tickets", nil)
	request.Header.Set("Origin", "https://other.example.com")
	handler.ServeHTTP(blocked, request)
	require.Equal(t, http.StatusForbidden, blocked.Code)
}
