package tests

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUpdate(t *testing.T) {
	session, err := createSessionAdmin()
	require.NoError(t, err)

	t.Run("an unofficial build has no update", func(t *testing.T) {
		response := CallAPI("GET", "/api/update", nil, session)
		require.Equal(t, http.StatusOK, response.Code)
		require.JSONEq(t, `{"current": "nightly", "available": false, "running": []}`, response.Body.String())

		response = CallAPI("POST", "/api/update", nil, session)
		require.Equal(t, http.StatusNotFound, response.Code)
	})

	t.Run("needs a login", func(t *testing.T) {
		response := CallAPI("GET", "/api/update", nil, "")
		require.NotEqual(t, http.StatusOK, response.Code)
		response = CallAPI("POST", "/api/update", nil, "")
		require.NotEqual(t, http.StatusAccepted, response.Code)
		require.NotEqual(t, http.StatusNotFound, response.Code)
	})
}
