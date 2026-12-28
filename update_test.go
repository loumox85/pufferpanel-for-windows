package pufferpanel

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestUpdateChecker(t *testing.T) {
	calls := 0
	status := http.StatusForbidden
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"tag_name": "win-3.0.9-win.4", "html_url": "https://example.com/4"}`))
	}))
	defer server.Close()

	checker := &UpdateChecker{Url: server.URL}

	_, err := checker.Latest(false)
	require.Error(t, err)

	status = http.StatusOK
	for i := 0; i < 2; i++ {
		latest, err := checker.Latest(false)
		require.NoError(t, err)
		require.Equal(t, Release{Version: "3.0.9-win.4", Url: "https://example.com/4"}, latest)
	}
	require.Equal(t, 2, calls, "a failure is tried again, an answer is kept")

	checker.checked = time.Now().Add(-time.Minute)
	_, err = checker.Latest(false)
	require.NoError(t, err)
	require.Equal(t, 2, calls)
	for i := 0; i < 2; i++ {
		_, err = checker.Latest(true)
		require.NoError(t, err)
	}
	require.Equal(t, 3, calls, "a refresh asks again, but not twice in a row")
}
