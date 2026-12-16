package api

import (
	"net/http"

	"appleseum/backend/internal/wire"
)

func (a *Server) acquireApp(r *http.Request, v visit, input wire.AcquireRequest) (wire.AcquireResponse, error) {
	return v.space.AcquireApp(r.Context(), input.AdamId(), input.SessionId)
}
