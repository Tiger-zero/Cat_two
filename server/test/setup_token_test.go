package test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	coreuser "github.com/usememos/memos/core/user"
	"github.com/usememos/memos/proto/gen/api/apiconnect"
)

func TestStartupAdministratorSetupToken(t *testing.T) {
	ctx := t.Context()
	opts := instanceOptions{personal: true, dataDir: t.TempDir()}
	first := bootInstance(ctx, t, opts)
	path := filepath.Join(opts.dataDir, coreuser.SetupTokenFile)
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.EqualValues(t, 0o600, info.Mode().Perm())
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	code := strings.TrimSpace(string(raw))
	require.NotEmpty(t, code)

	first.shutdown(ctx)
	inst := bootInstance(ctx, t, opts)
	fields := map[string]string{"username": testAdminUsername, "password": testAdminPassword}
	register := func(token string, preview bool) int {
		req := inst.connectRequest(t, apiconnect.UserServiceCreateUserProcedure, "", map[string]any{"user": fields, "validateOnly": preview})
		req.Header.Set("X-Cat-Two-Setup-Token", token)
		status, _ := inst.readResponse(t, req)
		return status
	}

	for _, preview := range []bool{true, false} {
		require.Equal(t, http.StatusForbidden, register("", preview))
		require.Equal(t, http.StatusForbidden, register("invalid-code", preview))
	}
	require.Equal(t, http.StatusOK, register(code, true))
	require.FileExists(t, path)
	require.Equal(t, http.StatusOK, register(code, false))
	require.NoFileExists(t, path)
	require.Equal(t, http.StatusForbidden, register(code, false))
	inst.shutdown(ctx)

	restored := bootInstance(ctx, t, opts)
	require.NoFileExists(t, path)
	restored.signIn(t)
}
