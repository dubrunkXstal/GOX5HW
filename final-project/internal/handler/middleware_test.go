package handler

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/stretchr/testify/require"
)

func TestRequestLogMatchesResponse(t *testing.T) {
	for _, suppliedID := range []string{"", "client-id"} {
		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, nil))
		next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
		h := middleware.RequestID(requestLoggingMiddleware(logger)(next))
		req := httptest.NewRequest(http.MethodGet, "/example", nil)
		req.Header.Set("X-Request-ID", suppliedID)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		id := rec.Header().Get("X-Request-ID")
		require.NotEmpty(t, id)
		if suppliedID != "" {
			require.Equal(t, suppliedID, id)
		}
		var entry map[string]any
		require.NoError(t, json.Unmarshal(logs.Bytes(), &entry))
		require.Equal(t, id, entry["request_id"])
		require.Equal(t, "GET", entry["method"])
		require.Equal(t, "/example", entry["path"])
		require.EqualValues(t, http.StatusOK, entry["status"])
		require.Contains(t, entry, "duration")
	}
}

func TestRecoveryBeforeAndAfterWrite(t *testing.T) {
	for _, committed := range []bool{false, true} {
		var logs bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logs, nil))
		next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if committed {
				w.WriteHeader(http.StatusAccepted)
				_, _ = w.Write([]byte("already sent"))
			}
			panic("private panic detail")
		})
		h := middleware.RequestID(requestLoggingMiddleware(logger)(recoveryMiddleware(logger)(next)))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/panic", nil))
		if committed {
			require.Equal(t, http.StatusAccepted, rec.Code)
			require.Equal(t, "already sent", rec.Body.String())
		} else {
			require.Equal(t, http.StatusInternalServerError, rec.Code)
			require.JSONEq(t, `{"error":"internal server error","code":"INTERNAL_ERROR"}`, rec.Body.String())
		}
		decoder := json.NewDecoder(&logs)
		var incident, request map[string]any
		require.NoError(t, decoder.Decode(&incident))
		require.NoError(t, decoder.Decode(&request))
		require.Equal(t, "private panic detail", incident["panic"])
		require.Equal(t, rec.Header().Get("X-Request-ID"), incident["request_id"])
		require.EqualValues(t, rec.Code, request["status"])
	}
}
