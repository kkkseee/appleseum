package api

import (
	"net/http"

	"appleseum/backend/internal/wire"
)

func (a *Server) savedAccounts(r *http.Request, v visit) (wire.SavedAccounts, error) {
	return v.space.SavedAccounts(r.Context())
}

func (a *Server) pinAccount(r *http.Request, v visit, input wire.PinRequest) (wire.SavedAccounts, error) {
	return v.space.PinAccount(r.Context(), input.SessionId, input.Pinned)
}

func (a *Server) switchAccount(r *http.Request, v visit, input wire.SwitchRequest) (wire.Account, error) {
	return v.space.SwitchAccount(r.Context(), input.SessionId)
}
