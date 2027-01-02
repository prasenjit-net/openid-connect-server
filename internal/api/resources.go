package api

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/prasenjit-net/openid-connect-server/internal/identity"
)

func (h *authHandler) resourceFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, identity.ErrResourceNotFound):
		respondError(w, 404, "NOT_FOUND", "API resource not found.")
	case errors.Is(err, identity.ErrResourceExists):
		respondError(w, 409, "CONFLICT", "An API resource with this audience already exists.")
	case errors.Is(err, identity.ErrResourceManaged):
		respondError(w, 409, "MANAGED_IN_CONFIGURATION", "This API resource is managed in the server's configuration file. Change it there.")
	default:
		h.failure(w, err)
	}
}

func (h *authHandler) resources(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.ListResources(r.Context(), current(r).Session.Hash)
	if err != nil {
		h.resourceFailure(w, err)
		return
	}
	respondJSON(w, 200, map[string]any{"resources": result})
}

func (h *authHandler) resource(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.GetResource(r.Context(), current(r).Session.Hash, chi.URLParam(r, "id"))
	if err != nil {
		h.resourceFailure(w, err)
		return
	}
	respondJSON(w, 200, result)
}

func (h *authHandler) createResource(w http.ResponseWriter, r *http.Request) {
	var input identity.ResourceInput
	if !decode(w, r, &input) {
		return
	}
	result, err := h.service.CreateResource(r.Context(), current(r).Session.Hash, input)
	if err != nil {
		h.resourceFailure(w, err)
		return
	}
	respondJSON(w, 201, result)
}

func (h *authHandler) updateResource(w http.ResponseWriter, r *http.Request) {
	var change identity.ResourceChange
	if !decode(w, r, &change) {
		return
	}
	result, err := h.service.UpdateResource(r.Context(), current(r).Session.Hash, chi.URLParam(r, "id"), change)
	if err != nil {
		h.resourceFailure(w, err)
		return
	}
	respondJSON(w, 200, result)
}

func (h *authHandler) deleteResource(w http.ResponseWriter, r *http.Request) {
	if err := h.service.DeleteResource(r.Context(), current(r).Session.Hash, chi.URLParam(r, "id")); err != nil {
		h.resourceFailure(w, err)
		return
	}
	w.WriteHeader(204)
}
